//go:build !js

package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
)

var hostTestStreams federation.StreamDialer = trpclient.DialLink
