# Durations of 24 parts with the same number of tests, in seconds. The lane
# times are from Actions run 51856561652, spread over the tests of a lane by a
# local run with -v.
# Reweight boundaries, not individual tests: heap checks depend on test order.
# Retain equal counts for local runs and for packages with no timing history.
BEGIN {
	if (profile == "native") {
		if (pkg ~ /\/internal\/app$/) times = "4 6 20 3 21 4 7 33 3 6 3 3 37 6 32 3 2 16 2 6 4 4 6 14"
		if (pkg ~ /\/internal\/session$/) times = "60 71 49 33 10 47 21 43 17 43 41 35 34 17 31 24 14 7 9 11 21 8 36 11"
	}
	if (profile == "ghostty") {
		if (pkg ~ /\/internal\/app$/) times = "4 6 19 3 20 4 5 31 3 6 3 3 37 10 41 4 3 17 3 10 7 6 10 23"
		if (pkg ~ /\/internal\/session$/) times = "61 72 51 33 10 48 21 39 15 37 28 34 29 25 36 27 17 10 8 12 22 29 18 10"
	}
	per = int((total + lanes - 1) / lanes)
	parts = split(times, weight, " ")
	if (parts && total >= parts) {
		for (i = 1; i <= parts; i++) sum += weight[i]
	}
}
{
	if (sum) {
		cost = weight[int((NR - 1) * parts / total) + 1] * parts / total
		if (lane + 1 < lanes && elapsed + cost / 2 > (lane + 1) * sum / lanes) lane++
		elapsed += cost
	} else {
		lane = int((NR - 1) / per)
	}
	print > (prefix (lane + 0))
}
