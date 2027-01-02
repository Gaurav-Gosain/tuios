package theme

import (
	"image/color"
	"log"
	"slices"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	tint "github.com/lrstanley/bubbletint/v2"
)

var defaultSwatch = []color.Color{
	chromekit.Color("#ff5555"), chromekit.Color("#f1fa8c"), chromekit.Color("#50fa7b"),
	chromekit.Color("#8be9fd"), chromekit.Color("#6272a4"), chromekit.Color("#bd93f9"),
	chromekit.Color("#f8f8f2"), chromekit.Color("#282a36"),
}

// ThemeSwatch returns a small, representative set of colors for a theme id, for
// previewing it in the theme picker. Unknown or empty ids return the default
// palette.
func ThemeSwatch(id string) []color.Color {
	EnsureRegistry()
	t, ok := tint.GetTint(id)
	if !ok || t == nil {
		return defaultSwatch
	}
	return []color.Color{
		t.BrightRed, t.BrightYellow, t.BrightGreen,
		t.BrightCyan, t.BrightBlue, t.BrightPurple,
		t.Fg, t.Bg,
	}
}

var ensureRegistryOnce sync.Once

// EnsureRegistry populates the tint registry with the built-in tints and any
// custom themes, without enabling theming or changing the current theme. This
// lets the settings page list and preview themes even when the session started
// with no theme selected.
func EnsureRegistry() {
	ensureRegistryOnce.Do(func() {
		newBuiltinRegistry()
		registerCharmToneThemes()
		registerGiltTheme()
		registerCraftedThemes()
		registerOmarchyThemes()
		rememberBuiltins()
		if themesDir, err := GetThemesDir(); err == nil {
			if _, err := LoadCustomThemes(themesDir); err != nil {
				log.Printf("Warning: error loading custom themes: %v", err)
			}
		}
	})
}

var (
	themeIDsMu     sync.RWMutex
	themeIDsCached []string
)

func invalidateThemeIDs() {
	themeIDsMu.Lock()
	themeIDsCached = nil
	themeIDsMu.Unlock()
}

func registerTint(t *tint.Tint) {
	tint.Register(t)
	invalidateThemeIDs()
}

func unregisterTintIDs(ids ...string) {
	tint.UnregisterIDs(ids...)
	invalidateThemeIDs()
}

// AvailableThemes returns the sorted list of registered theme IDs (built-in
// tints plus any custom themes loaded from the user's themes directory). The
// list is used by the in-app settings page to cycle themes.
func AvailableThemes() []string {
	EnsureRegistry()
	themeIDsMu.RLock()
	cached := themeIDsCached
	themeIDsMu.RUnlock()
	if cached != nil {
		return slices.Clone(cached)
	}
	ids := tint.TintIDs()
	themeIDsMu.Lock()
	themeIDsCached = ids
	themeIDsMu.Unlock()
	return slices.Clone(ids)
}

// CurrentThemeID returns the ID of the active theme, or an empty string when
// theming is disabled.
func CurrentThemeID() string {
	t := Current()
	if t == nil {
		return ""
	}
	return t.ID
}

// DisplayName is a registered theme's name for people, "Tokyo Night
// Storm" for tokyo_night_storm, and the id for a theme with none.
func DisplayName(id string) string {
	EnsureRegistry()
	if t, ok := tint.GetTint(id); ok && t != nil && t.DisplayName != "" {
		return t.DisplayName
	}
	return id
}

// ThemeIsDark reports whether a registered theme is a dark one, as its file or
// the built-in table says.
func ThemeIsDark(id string) (dark, ok bool) {
	t, ok := tint.GetTint(id)
	if !ok || t == nil {
		return false, false
	}
	return t.Dark, true
}
