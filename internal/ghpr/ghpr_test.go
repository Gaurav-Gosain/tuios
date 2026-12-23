package ghpr

import "testing"

func TestPullRequestURL(t *testing.T) {
	for _, url := range []string{"https://github.com/o/r/pull/7", "https://github.com/a-b/c.d/pull/123/"} {
		if !IsURL(url) {
			t.Errorf("IsURL rejected %q", url)
		}
	}
	for _, url := range []string{"https://github.com/o/r/issues/7", "https://github.com/o/r/pull/x"} {
		if IsURL(url) {
			t.Fatalf("IsURL accepted %q", url)
		}
		if _, err := ViewURL(t.Context(), url); err == nil {
			t.Errorf("ViewURL accepted %q", url)
		}
	}
}

func TestLoginPattern(t *testing.T) {
	for _, login := range []string{"a", "example-123"} {
		if !githubLogin().MatchString(login) {
			t.Errorf("rejected login %q", login)
		}
	}
	for _, login := range []string{"", "-example", "example-", "two--hyphens"} {
		if githubLogin().MatchString(login) {
			t.Errorf("accepted login %q", login)
		}
	}
}
