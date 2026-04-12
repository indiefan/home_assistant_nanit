package app

import (
	"github.com/indiefan/home_assistant_nanit/pkg/mqtt"
	"time"
)

// Opts - application run options
type Opts struct {
	NanitCredentials NanitCredentials
	SessionFile      string
	DataDirectories  DataDirectories
	HTTPEnabled      bool
	MQTT             *mqtt.Opts
	RTMP             *RTMPOpts
	EventPolling     EventPollingOpts
	WebSocketReset   WebSocketResetOpts
	Notifications    NotificationOpts
}

// NanitCredentials - user credentials for Nanit account
type NanitCredentials struct {
	Email        string
	Password     string
	RefreshToken string
}

// DataDirectories - dictionary of dir paths
type DataDirectories struct {
	BaseDir  string
	VideoDir string
	LogDir   string
}

// RTMPOpts - options for RTMP streaming
type RTMPOpts struct {
	// IP:Port of the interface on which we should listen
	ListenAddr string

	// IP:Port under which can Cam reach the RTMP server
	PublicAddr string
}

type EventPollingOpts struct {
	Enabled         bool
	PollingInterval time.Duration
	MessageTimeout  time.Duration
}

// WebSocketResetOpts - options for auto-reconnecting websocket on failed MQTT commands
type WebSocketResetOpts struct {
	Enabled        bool
	CommandTimeout time.Duration
}

// NotificationOpts - options for the notification polling system
type NotificationOpts struct {
	Enabled                bool
	PollInterval           time.Duration
	Jitter                 float64
	MaxBackoff             time.Duration
	EnableSleepTracking    bool
	SleepEventPollInterval time.Duration
	StatsPollInterval      time.Duration
}
