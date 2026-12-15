//go:build linux

package browser

import (
	"log"
	"sync"

	"github.com/ebitengine/purego"
)

var webkit struct {
	once       sync.Once
	settings   func(view uintptr) uintptr
	clipboard  func(settings uintptr, on int32)
	fileAccess func(settings uintptr, on int32)
}

func loadWebKit() bool {
	webkit.once.Do(func() {
		lib, err := purego.Dlopen("libwebkitgtk-6.0.so.4", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			log.Printf("guios: browser: %v", err)
			return
		}
		purego.RegisterLibFunc(&webkit.settings, lib, "webkit_web_view_get_settings")
		purego.RegisterLibFunc(&webkit.clipboard, lib, "webkit_settings_set_javascript_can_access_clipboard")
		purego.RegisterLibFunc(&webkit.fileAccess, lib, "webkit_settings_set_allow_file_access_from_file_urls")
	})
	return webkit.settings != nil
}

func lockWebView(view uintptr) {
	if view == 0 || !loadWebKit() {
		return
	}
	s := webkit.settings(view)
	webkit.clipboard(s, 0)
	webkit.fileAccess(s, 0)
}
