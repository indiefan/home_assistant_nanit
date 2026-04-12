package rtmpserver

import (
	"sync"
	"time"

	"github.com/notedit/rtmp/av"
	"github.com/rs/zerolog/log"
)

// SourceIDLocal is the source ID for the local camera publisher.
const SourceIDLocal = 1

// PersistentBroadcaster keeps subscribers connected across publisher reconnections.
// When a publisher disconnects and reconnects, subscribers stay connected and
// timestamps are remapped to be monotonically increasing.
type PersistentBroadcaster struct {
	babyUID string

	mu          sync.RWMutex
	subscribers map[*Subscription]struct{}
	headerPkts  []av.Packet
	closed      bool

	// Timestamp remapping state
	tsMu            sync.Mutex
	lastSourceID    int
	lastTimestamp   time.Duration
	timestampOffset time.Duration
	initialized     bool

	// Keyframe tracking — don't forward until we have a keyframe from the publisher
	keyframeReceived bool

	// Diagnostic tracking
	lastPacketWallTime time.Time
	droppedPackets     int64
}

// Subscription represents a subscriber to the broadcaster.
type Subscription struct {
	pktChan     chan av.Packet
	broadcaster *PersistentBroadcaster
	closed      bool
	closeMu     sync.Mutex
}

// NewPersistentBroadcaster creates a new persistent broadcaster for the given baby.
func NewPersistentBroadcaster(babyUID string) *PersistentBroadcaster {
	return &PersistentBroadcaster{
		babyUID:     babyUID,
		subscribers: make(map[*Subscription]struct{}),
		headerPkts:  make([]av.Packet, 0),
	}
}

// Subscribe creates a new subscription to receive packets.
func (pb *PersistentBroadcaster) Subscribe() *Subscription {
	pb.mu.Lock()
	defer pb.mu.Unlock()

	if pb.closed {
		return nil
	}

	sub := &Subscription{
		pktChan:     make(chan av.Packet, 500),
		broadcaster: pb,
	}

	pb.subscribers[sub] = struct{}{}

	// Send stored header packets to new subscriber
	for _, hdr := range pb.headerPkts {
		select {
		case sub.pktChan <- hdr:
		default:
		}
	}

	return sub
}

// Packets returns the channel to receive packets from.
func (s *Subscription) Packets() <-chan av.Packet {
	return s.pktChan
}

// Unsubscribe removes this subscription from the broadcaster.
func (s *Subscription) Unsubscribe() {
	s.closeMu.Lock()
	if s.closed {
		s.closeMu.Unlock()
		return
	}
	s.closed = true
	close(s.pktChan)
	s.closeMu.Unlock()

	s.broadcaster.removeSubscriber(s)
}

func (pb *PersistentBroadcaster) removeSubscriber(sub *Subscription) {
	pb.mu.Lock()
	defer pb.mu.Unlock()
	delete(pb.subscribers, sub)
}

// Broadcast sends a packet to all subscribers with timestamp remapping.
func (pb *PersistentBroadcaster) Broadcast(pkt av.Packet, sourceID int) {
	// Handle header packets (type > 2)
	if pkt.Type > 2 {
		pb.handleHeaderPacket(pkt, sourceID)
		return
	}

	pb.tsMu.Lock()

	// Track if we've received a keyframe
	if pkt.IsKeyFrame && !pb.keyframeReceived {
		pb.keyframeReceived = true
		log.Debug().
			Str("baby_uid", pb.babyUID).
			Int("source_id", sourceID).
			Msg("First keyframe received from publisher")
	}

	// Don't forward until we have a keyframe (prevents decoder errors)
	if !pb.keyframeReceived {
		pb.tsMu.Unlock()
		return
	}

	// Diagnostic: check for long gaps (camera stalls)
	now := time.Now()
	if !pb.lastPacketWallTime.IsZero() {
		gap := now.Sub(pb.lastPacketWallTime)
		if gap > 2*time.Second {
			log.Warn().
				Str("baby_uid", pb.babyUID).
				Dur("gap", gap).
				Bool("is_keyframe", pkt.IsKeyFrame).
				Msg("Long gap between packets detected (camera stall?)")
		}
	}
	pb.lastPacketWallTime = now
	pb.tsMu.Unlock()

	// Remap timestamp for continuity
	pkt = pb.remapTimestamp(pkt, sourceID)

	// Distribute to all subscribers
	pb.mu.RLock()
	defer pb.mu.RUnlock()

	droppedThisRound := 0
	for sub := range pb.subscribers {
		sub.closeMu.Lock()
		if !sub.closed {
			select {
			case sub.pktChan <- pkt:
			default:
				droppedThisRound++
			}
		}
		sub.closeMu.Unlock()
	}

	if droppedThisRound > 0 {
		pb.tsMu.Lock()
		pb.droppedPackets += int64(droppedThisRound)
		total := pb.droppedPackets
		pb.tsMu.Unlock()
		log.Warn().
			Str("baby_uid", pb.babyUID).
			Int("dropped_now", droppedThisRound).
			Int64("total_dropped", total).
			Bool("is_keyframe", pkt.IsKeyFrame).
			Msg("Packet(s) dropped due to full subscriber buffer")
	}
}

func (pb *PersistentBroadcaster) handleHeaderPacket(pkt av.Packet, sourceID int) {
	pb.tsMu.Lock()
	sourceChanged := pb.initialized && sourceID != pb.lastSourceID
	if sourceChanged {
		pb.mu.Lock()
		pb.headerPkts = make([]av.Packet, 0)
		pb.mu.Unlock()
		log.Debug().Str("baby_uid", pb.babyUID).Int("source_id", sourceID).Msg("Cleared headers for source reconnection")
	}
	pb.lastSourceID = sourceID
	// Reset keyframe tracking on source change so we wait for a new keyframe
	if sourceChanged {
		pb.keyframeReceived = false
	}
	pb.tsMu.Unlock()

	pb.mu.Lock()
	pb.headerPkts = append(pb.headerPkts, pkt)
	pb.mu.Unlock()
}

func (pb *PersistentBroadcaster) remapTimestamp(pkt av.Packet, sourceID int) av.Packet {
	pb.tsMu.Lock()
	defer pb.tsMu.Unlock()

	if !pb.initialized {
		pb.initialized = true
		pb.lastSourceID = sourceID
		pb.lastTimestamp = pkt.Time
		pb.timestampOffset = 0
		return pkt
	}

	if sourceID != pb.lastSourceID {
		// Source changed — calculate offset to maintain continuity
		frameInterval := 33 * time.Millisecond // ~30fps
		pb.timestampOffset = pb.lastTimestamp + frameInterval - pkt.Time
		pb.lastSourceID = sourceID
	}

	// Apply offset
	remappedPkt := pkt
	remappedPkt.Time = pkt.Time + pb.timestampOffset

	// Ensure monotonic (safety check)
	if remappedPkt.Time <= pb.lastTimestamp {
		remappedPkt.Time = pb.lastTimestamp + time.Millisecond
	}

	pb.lastTimestamp = remappedPkt.Time
	return remappedPkt
}

// Close shuts down the broadcaster and closes all subscriber channels.
func (pb *PersistentBroadcaster) Close() {
	pb.mu.Lock()
	defer pb.mu.Unlock()

	if pb.closed {
		return
	}
	pb.closed = true

	for sub := range pb.subscribers {
		sub.closeMu.Lock()
		if !sub.closed {
			sub.closed = true
			close(sub.pktChan)
		}
		sub.closeMu.Unlock()
	}
	pb.subscribers = make(map[*Subscription]struct{})
}

// SubscriberCount returns the current number of subscribers.
func (pb *PersistentBroadcaster) SubscriberCount() int {
	pb.mu.RLock()
	defer pb.mu.RUnlock()
	return len(pb.subscribers)
}
