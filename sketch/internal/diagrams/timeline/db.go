package timeline

import (
	"tuios.dev/sketch/internal/diagrams/common"
	"tuios.dev/sketch/internal/js"
	"tuios.dev/sketch/internal/types"
)

type TimelinePeriod struct {
	text         string
	events       []string
	section      string
	sectionIndex int
}

type TimelineDb struct {
	title     string
	accTitle  string
	accDescr  string
	direction string
	sections  []string
	periods   []TimelinePeriod

	currentSection string
}

func newTimelineDb() *TimelineDb {
	return &TimelineDb{direction: "LR"}
}

func (db *TimelineDb) setDiagramTitle(text string) { db.title = text }

func (db *TimelineDb) setAccTitle(text string) { db.accTitle = js.TrimStart(text) }

func (db *TimelineDb) setAccDescription(text string) { db.accDescr = common.DedentDescription(text) }

func (db *TimelineDb) setDirection(direction string) { db.direction = direction }

func (db *TimelineDb) addSection(text string) {
	db.currentSection = text
	db.sections = append(db.sections, text)
}

func (db *TimelineDb) addTask(period string, _ int, event string) {
	var events []string
	if event != "" {
		events = []string{event}
	}
	db.periods = append(db.periods, TimelinePeriod{
		text:         period,
		events:       events,
		section:      db.currentSection,
		sectionIndex: len(db.sections) - 1,
	})
}

func (db *TimelineDb) addEvent(event string) {
	if len(db.periods) == 0 {
		types.Throw("An event needs a time period before it.", types.CodeSemantic, types.ErrorInfo{Type: "timeline"})
	}
	period := &db.periods[len(db.periods)-1]
	period.events = append(period.events, event)
}
