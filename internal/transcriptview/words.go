package transcriptview

import (
	"cmp"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

// StepTime is the tense of a step label.
type StepTime int

const (
	StepDone StepTime = iota
	StepRuns
	StepAsked
)

// ExactCommand returns the recorded command, including wrappers and line breaks.
func (e *Entry) ExactCommand() string { return cmp.Or(e.Command, e.Target) }

var tailPipe = regexp.MustCompile(`[ \t]+2>&1[ \t]*\|[ \t]*tail(?:[ \t]+(?:-n[ \t]*|-)?[0-9]+)?$`)

func stepCommand(cmd string) string {
	for range 2 {
		if loc := tailPipe.FindStringIndex(cmd); loc != nil {
			cmd = cmd[:loc[0]]
		}
		cmd = CommandLabel(cmd)
	}
	return cmd
}

var knownCommands = map[string][3]string{
	"go test ./...":     {"Ran the tests", "Running all tests", "Run the tests"},
	"pytest":            {"Ran the tests", "Running all tests", "Run the tests"},
	"python -m pytest":  {"Ran the tests", "Running all tests", "Run the tests"},
	"jest":              {"Ran the tests", "Running all tests", "Run the tests"},
	"npx jest":          {"Ran the tests", "Running all tests", "Run the tests"},
	"cargo test":        {"Ran the tests", "Running all tests", "Run the tests"},
	"go build ./...":    {"Built the project", "Building the project", "Build the project"},
	"cargo build":       {"Built the project", "Building the project", "Build the project"},
	"golangci-lint run": {"Checked the code", "Checking the code", "Check the code"},
	"npm run lint":      {"Ran the linter", "Running the linter", "Run the linter"},
	"git status":        {"Checked Git status", "Checking Git status", "Check Git status"},
	"git diff":          {"Checked the changes", "Checking the changes", "Check the changes"},
	"git log":           {"Read the commit history", "Reading the commit history", "Read the commit history"},
	"npm install":       {"Installed dependencies", "Installing dependencies", "Install dependencies"},
	"npm ci":            {"Installed dependencies", "Installing dependencies", "Install dependencies"},
	"ls":                {"Listed files", "Listing files", "List files"},
}

// StepWords describes a call without changing its target or command.
func StepWords(e *Entry, when StepTime) string {
	verb, object := StepParts(e, when)
	return strings.TrimSpace(verb + " " + object)
}

// StepParts separates the action from its object for clients that style them
// independently. A description supplied by the agent stays intact.
func StepParts(e *Entry, when StepTime) (verb, object string) {
	if e.Kind == KindThinking {
		return [3]string{"Thought", "Thinking", "Think"}[when], ""
	}
	target := oneLine(e.Target)
	if e.Diff != nil {
		target = cmp.Or(e.Diff.File, target)
	}
	var words [3]string
	switch ToolAction(e.Tool, e.Diff != nil) {
	case ActionEdit:
		words = [3]string{"Changed", "Changing", "Change"}
		if e.Created {
			words = [3]string{"Created", "Creating", "Create"}
		}
		target = path.Base(target)
	case ActionRead:
		words, target = [3]string{"Read", "Reading", "Read"}, path.Base(target)
	case ActionSearch:
		words = [3]string{"Searched for", "Searching for", "Search for"}
	case ActionWeb:
		words = [3]string{"Searched the web for", "Searching the web for", "Search the web for"}
		if u, err := url.Parse(target); err == nil && u.Host != "" {
			target = u.Host + u.EscapedPath()
			words = [3]string{"Read", "Reading", "Read"}
		}
	case ActionCommand:
		if d := oneLine(e.Description); d != "" {
			return "", d
		}
		target = stepCommand(e.ExactCommand())
		if label, ok := knownCommands[target]; ok && !e.Truncated && !strings.Contains(e.ExactCommand(), "GOFLAGS=") && !strings.Contains(e.ExactCommand(), "PYTEST_ADDOPTS=") {
			verb, object, _ = strings.Cut(label[when], " ")
			return verb, object
		}
		words = [3]string{"Ran", "Running", "Run"}
	case ActionWait:
		words = [3]string{"Waited", "Waiting", "Wait"}
		if target != "" {
			return words[when] + " for", target
		}
		return words[when], target
	case ActionQuestion:
		words = [3]string{"Asked you", "Asking you", "Ask you"}
	case ActionHelper:
		words = [3]string{"Started a helper", "Starting a helper", "Start a helper"}
		return words[when], target
	default:
		return e.Tool, target
	}
	if target == "" || target == "." {
		words, target = [3]string{"Used", "Using", "Use"}, e.Tool
	}
	return words[when], target
}

// StepResult is the short result to the right of a step.
func StepResult(e, result *Entry) string {
	if e.Status == StatusDeclined {
		return "You declined"
	}
	if e.Status == StatusRunning {
		return ""
	}
	var parts []string
	if d := e.Diff; d != nil && e.Status != StatusError {
		if d.Added > 0 {
			parts = append(parts, "+"+itoa(d.Added))
		}
		if d.Removed > 0 {
			parts = append(parts, "-"+itoa(d.Removed))
		}
		return strings.Join(parts, " ")
	}
	action := ToolAction(e.Tool, e.Diff != nil)
	var ms int64
	if action == ActionHelper && e.Helper != nil {
		if e.Helper.State != "" {
			parts = append(parts, e.Helper.State)
		}
		if e.Helper.DurationMS >= 1000 {
			parts = append(parts, Duration(1, 1+e.Helper.DurationMS))
		}
		if len(parts) > 0 {
			return strings.Join(parts, ", ")
		}
	}
	if action == ActionQuestion && len(e.Questions) == 1 && e.Questions[0].Answer != "" {
		return "You chose " + e.Questions[0].Answer
	}
	if result != nil {
		ms = result.DurationMS
		if ms == 0 && e.At > 0 {
			ms = result.At - e.At
		}
		if action == ActionCommand {
			runner := testRunner(e.ExactCommand())
			report := result.Report
			if runner != "" && report == nil && !result.Truncated {
				report = testReport(result.Text)
			}
			if report != nil && report.Runner == runner && (e.Status != StatusError || report.Failed > 0) {
				if report.Passed > 0 {
					parts = append(parts, itoa(report.Passed)+" pass")
				}
				if report.Failed > 0 {
					parts = append(parts, itoa(report.Failed)+" failed")
				}
			}
			if len(parts) == 0 && result.ExitCode != nil {
				parts = append(parts, "exit "+strconv.Itoa(*result.ExitCode))
			}
		}
		if counts := result.Matches; counts != nil && e.Status != StatusError {
			if action == ActionWeb && counts.Web != nil {
				parts = append(parts, plural.CountAs(*counts.Web, "result", "results"))
			}
			if action == ActionSearch {
				if counts.Places != nil {
					parts = append(parts, plural.CountAs(*counts.Places, "place", "places"))
				}
				if counts.Files != nil {
					parts = append(parts, plural.CountAs(*counts.Files, "file", "files"))
				}
			}
		}
		if !result.Truncated && action == ActionRead && e.Status != StatusError {
			n := 0
			for l := range strings.Lines(result.Text) {
				if strings.TrimSpace(l) != "" {
					n++
				}
			}
			if n > 0 {
				parts = append(parts, plural.CountAs(n, "line", "lines"))
			}
		}
	}
	if len(parts) == 0 && e.Status == StatusError {
		parts = append(parts, "Failed")
	}
	if ms > 10000 || action == ActionWait && ms >= 1000 {
		parts = append(parts, Duration(1, 1+ms))
	}
	return strings.Join(parts, ", ")
}
