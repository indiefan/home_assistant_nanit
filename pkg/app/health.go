package app

import (
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/indiefan/home_assistant_nanit/pkg/baby"
	"github.com/rs/zerolog/log"
)

const healthGracePeriod = 10 * time.Minute

func startHealthServer(babyStateManager *baby.StateManager) {
	var mu sync.Mutex
	var unhealthySince *time.Time

	mux := http.NewServeMux()

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		states := babyStateManager.GetAllBabyStates()

		if len(states) == 0 {
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, "no babies registered")
			return
		}

		healthy := true
		var reason string
		for uid, state := range states {
			if !state.GetIsWebsocketAlive() {
				healthy = false
				reason = fmt.Sprintf("websocket disconnected for %s", uid)
				break
			}
			if state.GetStreamState() == baby.StreamState_Unhealthy {
				healthy = false
				reason = fmt.Sprintf("stream unhealthy for %s", uid)
				break
			}
		}

		mu.Lock()
		defer mu.Unlock()

		if healthy {
			unhealthySince = nil
			w.WriteHeader(http.StatusOK)
			fmt.Fprint(w, "ok")
			return
		}

		// Track when the stream first became unhealthy
		now := time.Now()
		if unhealthySince == nil {
			unhealthySince = &now
			log.Warn().Str("reason", reason).Msg("Stream unhealthy, starting grace period for recovery")
		}

		elapsed := now.Sub(*unhealthySince)
		if elapsed < healthGracePeriod {
			// Still within grace period — report healthy so the Go fix can attempt recovery
			w.WriteHeader(http.StatusOK)
			fmt.Fprintf(w, "recovering (%.0fs/%s): %s", elapsed.Seconds(), healthGracePeriod, reason)
			return
		}

		// Grace period expired — report unhealthy to trigger restart
		log.Error().Str("reason", reason).Dur("down_for", elapsed).Msg("Stream unhealthy beyond grace period")
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprintf(w, "unhealthy for %s: %s", elapsed.Round(time.Second), reason)
	})

	log.Info().Msg("Health server started on :8080")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		log.Error().Err(err).Msg("Health server failed")
	}
}
