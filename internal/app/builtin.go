package app

import (
	"seeall/internal/plugin"
	"seeall/internal/plugins/ai"
	"seeall/internal/plugins/bluetooth"
	"seeall/internal/plugins/custom"
	"seeall/internal/plugins/docker"
	"seeall/internal/plugins/gamepad"
	"seeall/internal/plugins/mouse"
	"seeall/internal/plugins/phoneaudio"
	"seeall/internal/plugins/servers"
	"seeall/internal/plugins/services"
	"seeall/internal/plugins/system"
)

// Builtin returns the plugins SeeAll ships, in the order the sidebar shows
// their kinds.
//
// Adding one is the whole extension point: a package that implements
// plugin.Plugin goes in the slice, and the app gives it a page, a settings
// form, persistence and a tray entry.
func Builtin() []plugin.Plugin {
	return []plugin.Plugin{
		mouse.Plugin{},
		bluetooth.Plugin{},
		phoneaudio.Plugin{},
		gamepad.Plugin{},
		system.Plugin{},
		servers.Plugin{},
		services.Plugin{},
		docker.Plugin{},
		ai.Plugin{},
		custom.Plugin{},
	}
}
