package app

import (
	"strconv"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type settingsRow struct {
	path  string
	label string
	build func(*OS) settingItem
}

func opt(path string) settingsRow { return settingsRow{path: path} }

func custom(covers string, item settingItem) settingsRow {
	return settingsRow{path: covers, build: func(*OS) settingItem { return item }}
}

var settingInverted = map[string]bool{
	"appearance.hide_window_buttons": true,
	"appearance.hide_scrollbar":      true,
	"appearance.hide_clock":          true,
}

var settingSteps = map[string]int{
	"appearance.scrollback_lines":          1000,
	"appearance.zoom_max_width":            10,
	"appearance.dim_unfocused":             5,
	"appearance.modal_dim":                 5,
	"appearance.popup_dim":                 5,
	"appearance.animation_speed":           25,
	"appearance.theme_transition_duration": 50,
	"motion.workspace_ms":                  50,
	"motion.layout_ms":                     50,
	"motion.zoom_ms":                       50,
	"motion.overlays_ms":                   20,
	"motion.scroll_ms":                     50,
	"hints.dim":                            5,
	"appearance.sidebar.width":             2,
}

func settingLabel(path string) string {
	if label, ok := settingLabelsMap()[path]; ok {
		return label
	}
	segment := path
	if i := strings.LastIndex(path, "."); i >= 0 {
		segment = path[i+1:]
	}
	words := strings.ReplaceAll(segment, "_", " ")
	if words == "" {
		return path
	}
	return strings.ToUpper(words[:1]) + words[1:]
}

func (m *OS) optionValue(path string) string {
	o, ok := config.LookupOption(path)
	if !ok {
		return ""
	}
	if m.UserConfig == nil {
		return o.Default
	}
	value, ok := config.GetOptionValue(m.UserConfig, path)
	if !ok {
		return o.Default
	}
	return value
}

func (m *OS) optionEffective(path string) string {
	o, ok := config.LookupOption(path)
	if !ok {
		return ""
	}
	value := m.optionValue(path)
	switch o.Type {
	case config.OptionString:
		if value == "" && len(o.Accepted) > 0 {
			if o.Default != "" {
				return o.Default
			}
			return o.Accepted[0]
		}
	case config.OptionInt:
		if value == "0" && o.Default != "0" && !config.FileKeyIsSet(m.UserConfig, path) {
			return o.Default
		}
	}
	return value
}

func (m *OS) optionInt(path string) int {
	n, err := strconv.Atoi(m.optionEffective(path))
	if err != nil {
		return 0
	}
	return n
}

func (m *OS) optionBool(path string) bool {
	return m.optionEffective(path) == "true"
}

func (m *OS) setOption(path, value string) {
	if m.UserConfig == nil {
		m.UserConfig = config.DefaultConfig()
		m.ConfigReadOnly = true
	}
	m.UserConfig.ReleaseOption(path)
	if err := m.setConfigFromRegistry(path, value); err != nil {
		m.ShowNotification(err.Error(), "error", m.Settings.NotificationDuration)
	}
}

var (
	regItemOnce sync.Once
	regItemOpts []config.Option
	regItemIdx  map[string]int
	regItemList []settingItem
)

func initRegistryItems() {
	regItemOnce.Do(func() {
		regItemOpts = config.Options()
		regItemIdx = make(map[string]int, len(regItemOpts))
		regItemList = make([]settingItem, len(regItemOpts))
		for i, o := range regItemOpts {
			regItemIdx[o.Path] = i
			regItemList[i] = buildRegistryItem(o.Path)
		}
	})
}

func (m *OS) registryItem(path string) settingItem {
	initRegistryItems()
	if i, ok := regItemIdx[path]; ok {
		return regItemList[i]
	}
	return buildRegistryItem(path)
}

func buildRegistryItem(path string) settingItem {
	o, ok := config.LookupOption(path)
	if !ok {
		return settingItem{Path: path, Label: path, Desc: "no registry entry at this path"}
	}

	item := settingItem{
		Path:    path,
		Label:   settingLabel(path),
		Desc:    o.Description,
		derived: true,
	}

	switch {
	case o.Color:
		coloured := colorSettingItem(path)
		coloured.Path = path
		coloured.derived = true
		return coloured

	case o.Type == config.OptionBool:
		invert := settingInverted[path]
		item.Control = controlBool
		item.boolVal = func(m *OS) bool { return m.optionBool(path) != invert }
		item.adjust = func(m *OS, _ int) {
			next := !(m.optionBool(path) != invert)
			m.setOption(path, strconv.FormatBool(next != invert))
		}

	case o.Type == config.OptionInt:
		lo, hi := o.Min, o.Max
		if hi <= 0 {
			hi = optionStepCeiling
		}
		step := 1
		if s, ok := settingSteps[path]; ok {
			step = s
		}
		item.Control = controlInt
		item.value = func(m *OS) string {
			return o.WithUnit(strconv.Itoa(m.optionInt(path)))
		}
		item.adjust = func(m *OS, dir int) {
			m.setOption(path, strconv.Itoa(clampInt(m.optionInt(path)+dir*step, lo, hi)))
		}
		item.setNum = func(m *OS, v int) {
			m.setOption(path, strconv.Itoa(clampInt(v, lo, hi)))
		}
		item.numMin, item.numMax = lo, hi
		if o.Percent {
			item.meter = func(m *OS) float64 {
				if hi <= lo {
					return 0
				}
				return float64(clampInt(m.optionInt(path), lo, hi)-lo) / float64(hi-lo)
			}
		}

	case len(o.Accepted) > 0:
		accepted := o.Accepted
		item.Control = controlEnum
		item.Options = accepted
		item.value = func(m *OS) string { return m.optionEffective(path) }
		item.adjust = func(m *OS, dir int) {
			m.setOption(path, cycleEnum(accepted, m.optionEffective(path), dir))
		}

	default:
		item.Control = controlString
		item.Placeholder = settingPlaceholdersMap()[path]
		item.Unset = settingUnsetMap()[path]
		if item.Unset == "" {
			item.Unset = "(default)"
		}
		if item.Placeholder != "" {
			item.Desc += ", e.g. " + item.Placeholder
		}
		item.value = func(m *OS) string { return m.optionValue(path) }
		item.setStr = func(m *OS, v string) { m.setOption(path, v) }
	}

	return item
}

const optionStepCeiling = 1000000

func (m *OS) resolveRows(rows []settingsRow) []settingItem {
	items := make([]settingItem, len(rows))
	for i, row := range rows {
		if row.build == nil {
			items[i] = m.registryItem(row.path)
		} else {
			items[i] = row.build(m)
			items[i].Path = row.path
		}
	}
	return items
}
