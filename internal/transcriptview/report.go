package transcriptview

import (
	"regexp"
	"strconv"
	"strings"
)

// TestReport holds counts from test results, never package or output line counts.
type TestReport struct {
	Runner string `json:"runner"`
	Passed int    `json:"passed,omitzero"`
	Failed int    `json:"failed,omitzero"`
}

func testRunner(command string) string {
	cmd := stepCommand(command)
	if strings.ContainsAny(cmd, "|;&<>␊") {
		return ""
	}
	for _, name := range []string{"go test", "pytest", "python -m pytest", "python3 -m pytest", "jest", "npx jest", "cargo test"} {
		if cmd == name || strings.HasPrefix(cmd, name+" ") {
			if _, suffix, ok := strings.Cut(name, "-m "); ok {
				return suffix
			}
			return strings.TrimPrefix(name, "npx ")
		}
	}
	return ""
}

var (
	pytestLine = regexp.MustCompile(`^(?:=+ )?([0-9]+ (?:passed|failed|skipped|errors?|warnings?|xfailed|xpassed|deselected)(?:, [0-9]+ (?:passed|failed|skipped|errors?|warnings?|xfailed|xpassed|deselected))*) in [0-9.]+s(?: =+)?$`)
	jestLine   = regexp.MustCompile(`^Tests:\s+(.+), [0-9]+ total$`)
	cargoLine  = regexp.MustCompile(`^test result: (?:ok|FAILED)\. ([0-9]+) passed; ([0-9]+) failed;`)
	countLine  = regexp.MustCompile(`([0-9]+) (passed|failed|errors?)\b`)
	goLine     = regexp.MustCompile(`^--- (PASS|FAIL): [^ ]+(?: \([0-9.]+s\))?$`)
	diagnostic = regexp.MustCompile(`(?i)^(?:--- FAIL:|FAIL(?:ED)?\b|fatal\b|panic:|error(?:\[\w+\])?[: ]|traceback \(|E +\S|.*?:[0-9]+(?::[0-9]+)?: |.*?: (?:fatal )?error:|thread .* panicked|assertionerror|exception:|● )`)
)

// FailureOutput starts at the first diagnostic, or at the start when none is marked.
func FailureOutput(text string) string {
	for rest := text; rest != ""; {
		line, next, _ := strings.Cut(rest, "\n")
		if diagnostic.MatchString(strings.TrimSpace(line)) {
			return rest
		}
		rest = next
	}
	return text
}

func testReport(text string) *TestReport {
	var r TestReport
	for line := range strings.Lines(text) {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "--- ") && goLine.MatchString(s):
			r.Runner = "go test"
			if strings.HasPrefix(s, "--- PASS:") {
				r.Passed++
			} else {
				r.Failed++
			}
		case strings.HasPrefix(s, "test result:"):
			if m := cargoLine.FindStringSubmatch(s); m != nil {
				r.Runner = "cargo test"
				p, _ := strconv.Atoi(m[1])
				f, _ := strconv.Atoi(m[2])
				r.Passed += p
				r.Failed += f
			}
		case strings.HasPrefix(s, "Tests:") || strings.Contains(s, " in "):
			m, runner := jestLine.FindStringSubmatch(s), "jest"
			if m == nil {
				m, runner = pytestLine.FindStringSubmatch(s), "pytest"
			}
			if m == nil {
				continue
			}
			r = TestReport{Runner: runner}
			for _, c := range countLine.FindAllStringSubmatch(m[1], -1) {
				n, _ := strconv.Atoi(c[1])
				if c[2] == "passed" {
					r.Passed += n
				} else {
					r.Failed += n
				}
			}
		}
	}
	if r.Runner == "" {
		return nil
	}
	return &r
}

var exitLine = regexp.MustCompile(`^(?:Exit code: |Process exited with code |Command exited with code |Command failed with exit code |exit |Exit Code: )(-?[0-9]+)\.?$`)

func (e *Entry) commandResult(text string) {
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if m := exitLine.FindStringSubmatch(line); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil {
				e.ExitCode = &n
			}
		} else if rest, ok := strings.CutPrefix(line, "Wall time: "); ok {
			if sec, err := strconv.ParseFloat(strings.TrimSuffix(rest, " seconds"), 64); err == nil && sec > 0 {
				e.DurationMS = int64(sec * 1000)
			}
		} else if line != "" && !strings.HasPrefix(line, "Chunk ID: ") {
			break
		}
	}
	if e.ExitCode != nil && *e.ExitCode != 0 {
		e.Status = StatusError
	}
}

func number(v any) *int {
	if n, ok := v.(float64); ok && n == float64(int(n)) {
		return new(int(n))
	}
	return nil
}

func reportedTests(s *Step, failed bool) []string {
	runner := testRunner(s.Target)
	if runner == "" {
		return nil
	}
	var names []string
	for line := range strings.Lines(s.Output) {
		line = strings.TrimSpace(line)
		var name string
		switch runner {
		case "go test":
			prefix := "--- PASS: "
			if failed {
				prefix = "--- FAIL: "
			}
			if rest, ok := strings.CutPrefix(line, prefix); ok {
				name, _, _ = strings.Cut(rest, " ")
			}
		case "pytest":
			status := " PASSED"
			if failed {
				status = " FAILED"
			}
			if strings.Contains(line, "::") {
				if failed && strings.HasPrefix(line, "FAILED ") {
					name, _, _ = strings.Cut(line[7:], " - ")
				} else if before, _, ok := strings.Cut(line, status); ok {
					name = before
				}
			}
		case "cargo test":
			end := " ... ok"
			if failed {
				end = " ... FAILED"
			}
			if strings.HasPrefix(line, "test ") && strings.HasSuffix(line, end) {
				name = strings.TrimSuffix(line[5:], end)
			}
		case "jest":
			prefix := "✓ "
			if failed {
				prefix = "✕ "
			}
			if rest, ok := strings.CutPrefix(line, prefix); ok {
				name, _, _ = strings.Cut(rest, " (")
			}
		}
		if name != "" {
			names = append(names, runner+"\x00"+name)
		}
	}
	return names
}

func commandReport(runner string, result *Entry) *TestReport {
	if runner == "" {
		return nil
	}
	report := result.Report
	if report == nil && !result.Truncated {
		report = testReport(result.Text)
	}
	if report == nil || report.Runner != runner {
		return nil
	}
	return report
}
