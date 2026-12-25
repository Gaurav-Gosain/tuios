# Durations of consecutive quarters, in seconds, from Actions run 51675480609.
# Reweight boundaries, not individual tests: heap checks depend on test order.
# Retain equal counts for local runs and for packages with no timing history.
BEGIN {
	if (profile == "native") {
		if (pkg ~ /\/internal\/app$/) times = "79 67 99 70"
		if (pkg ~ /\/internal\/session$/) times = "244 206 141 100"
	}
	if (profile == "ghostty") {
		if (pkg ~ /\/internal\/app$/) times = "119 97 193 161"
		if (pkg ~ /\/internal\/session$/) times = "253 203 185 128"
	}
	quarter = int((total + 3) / 4)
	per = int((total + lanes - 1) / lanes)
	if (times && total >= 16) {
		split(times, weight, " ")
		for (i = 1; i <= 4; i++) sum += weight[i]
	}
}
{
	if (sum) {
		q = int((NR - 1) / quarter) + 1
		cost = weight[q] / (q == 4 ? total - 3 * quarter : quarter)
		if (lane + 1 < lanes && elapsed + cost / 2 > (lane + 1) * sum / lanes) lane++
		elapsed += cost
	} else {
		lane = int((NR - 1) / per)
	}
	print > (prefix (lane + 0))
}
