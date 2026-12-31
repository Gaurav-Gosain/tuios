# Seconds for 24 equal parts of the test list, from run 51856561652 and a
# local run with -v. For session, scale each old lane to its median time in
# runs 52244937442, 52247282869 and 52254295066. Keep the relative weights
# inside each lane and split parts that span a lane boundary.
# Reweight boundaries, not individual tests: heap checks depend on test order.
# Retain equal counts for local runs and for packages with no timing history.
BEGIN {
	if (profile == "native") {
		if (pkg ~ /\/internal\/app$/) times = "4 6 20 3 21 4 7 33 3 6 3 3 37 6 32 3 2 16 2 6 4 4 6 14"
		if (pkg ~ /\/internal\/session$/) times = "79 86 60 56 17 78 32 66 27 78 75 73 71 37 113 88 51 26 33 23 43 16 73 22"
	}
	if (profile == "ghostty") {
		if (pkg ~ /\/internal\/app$/) times = "4 6 19 3 20 4 5 31 3 6 3 3 37 10 41 4 3 17 3 10 7 6 10 23"
		if (pkg ~ /\/internal\/session$/) times = "74 85 63 48 15 70 31 58 24 70 53 62 50 43 93 89 56 33 26 28 39 52 32 18"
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
