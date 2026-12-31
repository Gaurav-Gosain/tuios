#!/bin/sh
# Dock component: the network this machine is on. A click opens nmtui in a popup.
#
#   [dock.custom.network]
#   command = "~/.config/tuios/dock/network.sh"
#   refresh = "10s"
#   on-click = "tuios popup -- nmtui"
#
# Needs NetworkManager. Without it the script prints nothing, which hides the cell.
set -eu

command -v nmcli >/dev/null 2>&1 || exit 0

name=$(nmcli -t -f TYPE,NAME connection show --active 2>/dev/null |
	sed -n -e 's/^802-11-wireless://p' -e 's/^802-3-ethernet://p' | sed -e 's/\\:/:/g' -e 1q)

printf '%s\n' "${name:-offline}"
