package config

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/skills"
)

var notOptionSpans = map[string]string{
	"dock.ground":      "a theme role in config.md",
	"daemon.upgraded":  "a field of the hosts sync --json row in hosts.md",
	"daemon.restarted": "a field of the hosts sync --json row in hosts.md",
}

var optionSpan = regexp.MustCompile("`([a-z][a-z0-9_]*(?:\\.[a-z0-9_]+)+)`")

func skillFiles() map[string]string {
	files := map[string]string{"SKILL.md": skills.Core()}
	for _, topic := range skills.Topics() {
		files[topic.Name+".md"] = topic.Text
	}
	return files
}

// TestSkillTOMLKeysExist reads every TOML example in the agent skill and fails
// on a table or a key that UserConfig does not have. An agent copies these
// examples into the person's config, and tuios ignores a key it does not know.
// A block whose first line is a comment that names another TOML file, such as
// "# tuios-plugin.toml", is not a config example and is skipped.
//
// It fails on an unknown key; see TestSkillConfigLintCatchesEachForm.
func TestSkillTOMLKeysExist(t *testing.T) {
	checked := 0
	for name, text := range skillFiles() {
		problems, n := tomlKeyProblems("skills/tuios/"+name, text)
		checked += n
		for _, p := range problems {
			t.Error(p)
		}
	}
	if checked < 15 {
		t.Fatalf("found %d keys in the skill's TOML examples, want every one", checked)
	}
}

func optionSpanProblems(name, text string) (problems []string, checked int) {
	top := reflect.TypeFor[UserConfig]()
	for i, line := range strings.Split(text, "\n") {
		for _, m := range optionSpan.FindAllStringSubmatch(line, -1) {
			path := strings.Split(m[1], ".")
			if _, ok := tomlField(top, path[0]); !ok || notOptionSpans[m[1]] != "" {
				continue
			}
			checked++
			if !configPathExists(path) {
				problems = append(problems, fmt.Sprintf("%s:%d: %s is not a config option or table. Run tuios list-options to find the right path. A span that names something else goes in notOptionSpans", name, i+1, m[1]))
			}
		}
	}
	return problems, checked
}

// TestSkillOptionPathsExist fails on an option path the agent skill names in
// a code span, such as `appearance.dock_compact`, that the config does not
// have. An agent passes these paths to tuios set-config as they stand.
//
// It fails on an unknown path; see TestSkillConfigLintCatchesEachForm.
func TestSkillOptionPathsExist(t *testing.T) {
	checked := 0
	for name, text := range skillFiles() {
		problems, n := optionSpanProblems("skills/tuios/"+name, text)
		checked += n
		for _, p := range problems {
			t.Error(p)
		}
	}
	if checked < 40 {
		t.Fatalf("found %d option paths in the skill, want every one", checked)
	}
}

// TestSkillConfigLintCatchesEachForm is the negative control of the two skill
// config lints: an unknown table, an unknown key, and an unknown option path
// fail. A known path, and a span whose first part is no config table, pass.
func TestSkillConfigLintCatchesEachForm(t *testing.T) {
	text := "```toml\n# tuios-plugin.toml\napi = 1\n```\n" +
		"```toml\n[appearance]\nno_such_key = 1\n\n[no_such_table]\nx = 1\n```\n" +
		"Set `appearance.no_such_option`, not `appearance.dock_compact`. Edit `config.toml`.\n"
	got, _ := tomlKeyProblems("x.md", text)
	want := []string{
		"x.md:7: no key appearance.no_such_key in the config: no_such_key = 1",
		"x.md:9: no table [no_such_table] in the config",
		"x.md:10: no key no_such_table.x in the config: x = 1",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the TOML lint found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	spans, checked := optionSpanProblems("x.md", text)
	if checked != 2 || len(spans) != 1 || !strings.Contains(spans[0], "appearance.no_such_option") {
		t.Fatalf("the option path lint checked %d spans and found %v, want 2 checked and only appearance.no_such_option", checked, spans)
	}
}
