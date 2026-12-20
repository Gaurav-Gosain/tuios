package config

// AwakeConfig is the [awake] table: how this client shows keep awake. The
// mode itself is daemon.keep_awake, because the daemon holds the machine
// awake.
type AwakeConfig struct {
	// Animation plays a short coffee animation when you turn keep awake on
	// (default: true). appearance.motion = none and calm mode skip it.
	Animation *bool `toml:"animation"`
}

// AnimationOn reports whether the turn-on animation may play.
func (a AwakeConfig) AnimationOn() bool { return a.Animation == nil || *a.Animation }
