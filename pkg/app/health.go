package app

import (
	"fmt"
	"net/http"

	"github.com/indiefan/home_assistant_nanit/pkg/baby"
	"github.com/rs/zerolog/log"
)

func startHealthServer(babyStateManager *baby.StateManager) {
	mux := http.NewServeMux()

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		states := babyStateManager.GetAllBabyStates()

		if len(states) == 0 {
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, "no babies registered")
			return
		}

		for uid, state := range states {
			if !state.GetIsWebsocketAlive() {
				w.WriteHeader(http.StatusServiceUnavailable)
				fmt.Fprintf(w, "websocket disconnected for %s", uid)
				return
			}
			if state.GetStreamState() == baby.StreamState_Unhealthy {
				w.WriteHeader(http.StatusServiceUnavailable)
				fmt.Fprintf(w, "stream unhealthy for %s", uid)
				return
			}
		}

		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "ok")
	})

	log.Info().Msg("Health server started on :8080")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		log.Error().Err(err).Msg("Health server failed")
	}
}
