package rtmpserver

import (
	"net"
	"regexp"
	"sync"
	"time"

	"github.com/notedit/rtmp/format/rtmp"
	"github.com/rs/zerolog/log"
	"github.com/indiefan/home_assistant_nanit/pkg/baby"
)

// RTMPServer wraps the RTMP server and provides access to broadcasters.
type RTMPServer struct {
	handler *rtmpHandler
}

type rtmpHandler struct {
	babyStateManager  *baby.StateManager
	broadcastersMu    sync.RWMutex
	broadcastersByUID map[string]*PersistentBroadcaster
}

// NewRTMPServer creates a new RTMP server.
func NewRTMPServer(babyStateManager *baby.StateManager) *RTMPServer {
	return &RTMPServer{
		handler: newRtmpHandler(babyStateManager),
	}
}

// Run starts the RTMP server (blocking).
func (srv *RTMPServer) Run(addr string) {
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal().Str("addr", addr).Err(err).Msg("Unable to start RTMP server")
		panic(err)
	}

	log.Info().Str("addr", addr).Msg("RTMP server started")

	s := rtmp.NewServer()
	s.HandleConn = srv.handler.handleConnection

	for {
		nc, err := lis.Accept()
		if err != nil {
			time.Sleep(time.Second)
			continue
		}
		go s.HandleNetConn(nc)
	}
}

func newRtmpHandler(babyStateManager *baby.StateManager) *rtmpHandler {
	return &rtmpHandler{
		broadcastersByUID: make(map[string]*PersistentBroadcaster),
		babyStateManager:  babyStateManager,
	}
}

var rtmpURLRX = regexp.MustCompile(`^/local/([a-z0-9_-]+)$`)

func (s *rtmpHandler) handleConnection(c *rtmp.Conn, nc net.Conn) {
	sublog := log.With().Stringer("client_addr", nc.RemoteAddr()).Logger()

	submatch := rtmpURLRX.FindStringSubmatch(c.URL.Path)
	if len(submatch) != 2 {
		sublog.Warn().Str("path", c.URL.Path).Msg("Invalid RTMP stream requested")
		nc.Close()
		return
	}

	babyUID := submatch[1]
	sublog = sublog.With().Str("baby_uid", babyUID).Logger()

	if c.Publishing {
		sublog.Info().Msg("New local stream publisher connected")
		pb := s.getOrCreateBroadcaster(babyUID)

		s.babyStateManager.Update(babyUID, *baby.NewState().SetStreamState(baby.StreamState_Alive))

		for {
			pkt, err := c.ReadPacket()
			if err != nil {
				sublog.Warn().Err(err).Msg("Publisher stream closed unexpectedly")
				s.babyStateManager.Update(babyUID, *baby.NewState().SetStreamState(baby.StreamState_Unhealthy))
				return
			}

			pb.Broadcast(pkt, SourceIDLocal)
		}

	} else {
		sublog.Debug().Msg("New stream subscriber connected")
		subscription := s.getNewSubscriber(babyUID)

		if subscription == nil {
			sublog.Warn().Msg("No broadcaster registered yet, closing subscriber stream")
			nc.Close()
			return
		}

		closeC := c.CloseNotify()
		for {
			select {
			case pkt, open := <-subscription.Packets():
				if !open {
					sublog.Debug().Msg("Subscription closed")
					nc.Close()
					return
				}

				c.WritePacket(pkt)

			case <-closeC:
				sublog.Debug().Msg("Stream subscriber disconnected")
				subscription.Unsubscribe()
				return
			}
		}
	}
}

func (s *rtmpHandler) getOrCreateBroadcaster(babyUID string) *PersistentBroadcaster {
	s.broadcastersMu.Lock()
	defer s.broadcastersMu.Unlock()

	existing, exists := s.broadcastersByUID[babyUID]
	if exists {
		return existing
	}

	pb := NewPersistentBroadcaster(babyUID)
	s.broadcastersByUID[babyUID] = pb
	log.Info().Str("baby_uid", babyUID).Msg("Created persistent broadcaster")
	return pb
}

func (s *rtmpHandler) getNewSubscriber(babyUID string) *Subscription {
	s.broadcastersMu.RLock()
	pb, hasBroadcaster := s.broadcastersByUID[babyUID]
	s.broadcastersMu.RUnlock()

	if !hasBroadcaster {
		return nil
	}

	return pb.Subscribe()
}
