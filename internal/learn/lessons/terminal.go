package lessons

import (
	_ "embed"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/tarpack"
)

//go:generate go run ../../tarpack/gen.go terminal.tar.bz2 tracks.json tracks/basics.json

//go:embed terminal.tar.bz2
var terminalArchive string

// LoadTerminal reads only the tracks the terminal tutor offers.
func LoadTerminal() (*File, error) {
	files, err := tarpack.Unpack([]byte(terminalArchive))
	if err != nil {
		return nil, err
	}
	var idx index
	if err := jsonx.Unmarshal(files["tracks.json"], &idx); err != nil {
		return nil, err
	}
	f := &File{Version: idx.Version, Groups: idx.Groups, Coach: idx.Coach}
	for _, id := range Terminal {
		var tr Track
		if err := jsonx.Unmarshal(files["tracks/"+id+".json"], &tr); err != nil {
			return nil, err
		}
		if err := tr.check(); err != nil {
			return nil, err
		}
		f.Tracks = append(f.Tracks, &tr)
	}
	return f, nil
}
