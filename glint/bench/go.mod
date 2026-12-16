module tuios.dev/glint/bench

go 1.27.3

require (
	github.com/alecthomas/chroma/v2 v2.27.0
	samouly.fun/twig v0.0.0
	tuios.dev/glint v0.0.0
)

require github.com/dlclark/regexp2/v2 v2.2.1 // indirect

replace tuios.dev/glint => ../

replace samouly.fun/twig => ./_twig
