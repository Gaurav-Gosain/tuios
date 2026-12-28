#!/bin/sh
# Prints the build tags of the app: the parts of Tailscale that a phone needs
# stay, and every other part is left out, the log upload with them. The part
# advertiseroutes is here for its call "disconnect-control", which the node
# needs to stop without a crash.
#
#   GOFLAGS=-tags=$(tailnet/tags.sh) GOWORK=off mygo build -platform android/arm64 .
set -e
cd "$(dirname "$0")/.."
keep=netstack,gro,dns,nattraversal,udptransport,portmapper,health,ipnbus,tailnetlock,bakedroots,useproxy,useroutes,cachenetmap,serve,acme,advertiseroutes
GOFLAGS= GOWORK=off go run tailscale.com/cmd/featuretags --min --add="$keep"
