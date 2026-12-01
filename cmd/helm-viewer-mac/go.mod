// A separate module so the window library it needs never touches the server, the agent or the Windows viewer.
// The module name starts with "helm/" so it may use the internal viewer package.
module helm/cmd/helm-viewer-mac

go 1.24

require (
	github.com/hajimehoshi/ebiten/v2 v2.8.6
	helm v0.0.0
)

replace helm => ../..
