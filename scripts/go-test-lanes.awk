# Session weights scale the previous 24 blocks by the observed cost of
# each overlapping lane in run 52946163339, separately for each backend.
# Durations of 24 parts with the same number of tests, in seconds. The lane
# times are from Actions run 51856561652, spread over the tests of a lane by a
# local run with -v.
# Reweight boundaries, not individual tests: heap checks depend on test order.
# Retain equal counts for local runs and for packages with no timing history.
BEGIN {
	if (profile == "native") {
		if (pkg ~ /\/internal\/app$/) times = "4 6 20 3 21 4 7 33 3 6 3 3 37 6 32 3 2 16 2 6 4 4 6 14"
		if (pkg ~ /\/internal\/session$/) times = "92 83 52 58 17 81 35 71 29 77 73 61 60 32 113 88 51 26 33 25 46 17 79 24"
	}
	if (profile == "ghostty") {
		if (pkg ~ /\/internal\/app$/) times = "4 6 19 3 20 4 5 31 3 6 3 3 37 10 41 4 3 17 3 10 7 6 10 23"
		if (pkg ~ /\/internal\/session$/) times = "90 81 66 85 26 109 34 63 25 70 53 59 45 39 92 90 57 33 27 30 45 59 37 20"
	}
	# Three consecutive width tests dominate the phone package. Averaging
	# them over a block puts all three on the same runner. Local seconds
	# from a verbose run, with an estimate for the rest.
	if (profile == "mobile" && pkg ~ /\/phone$/) {
		other = 0.2
		seconds["TestABoxKeepsTheFocusAndItsPlace"] = 9
		seconds["TestNoCardAllowsWhatIsNotSeen"] = 27
		seconds["TestAPressStaysWithItsTarget"] = 12
		seconds["TestJoinedPress"] = 6
		seconds["TestKeyboardOnlyWhenAsked"] = 4
		seconds["TestEveryPageIsInReach"] = 4
		seconds["TestCornerOfTablet"] = 3
		seconds["TestNothingIsWiderThanTheScreen"] = 53
		seconds["TestNoRowIsWiderThanTheScreen"] = 17
		seconds["TestNoFileIsWiderThanTheScreen"] = 17
	}
	per = int((total + lanes - 1) / lanes)
	parts = split(times, weight, " ")
	if (parts && total >= parts) {
		for (i = 1; i <= parts; i++) sum += weight[i]
	}
}
{
	name[NR] = $0
	if (other) {
		parts = NR
		weight[NR] = ($0 in seconds ? seconds[$0] : other)
		sum += weight[NR]
	}
}
END {
	for (i = 1; i <= NR; i++) {
		if (sum) {
			cost = weight[int((i - 1) * parts / total) + 1] * parts / total
			if (lane + 1 < lanes && elapsed + cost / 2 > (lane + 1) * sum / lanes) lane++
			elapsed += cost
		} else {
			lane = int((i - 1) / per)
		}
		print name[i] > (prefix (lane + 0))
	}
}
