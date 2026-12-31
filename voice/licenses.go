package voice

import _ "embed"

//go:embed LICENSE.tinyasr
var apache string

//go:embed LICENSE.silero
var mit string

//go:embed NOTICE
var notice string

// Licenses returns the notices for display in an application.
func Licenses() string { return notice + "\n" + apache + "\n" + mit }
