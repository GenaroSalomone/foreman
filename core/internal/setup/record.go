package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"time"
)

// Record writes the marker and the flags `upgrade` replays.
func Record(o *Brain, log *Log) error {
	from := orElse(o.InstalledFrom, o.Source)
	text := fmt.Sprintf("{\n  \"installed_from\": \"%s\",\n  \"commit\": \"%s\",\n  \"version\": \"%s\"\n}\n", from, o.Commit, o.Version)
	changed, err := write(o.Brain+"/"+marker, []byte(text), false)
	if err != nil {
		return err
	}
	log.wrote(changed, marker, fmt.Sprintf(" (commit %s)", o.Commit))
	changed, err = record(o, time.Now())
	if err != nil {
		return errors.New("could not write " + o.Brain + "/" + recordRel)
	}
	log.wrote(changed, recordRel, " (what upgrade replays)")
	return nil
}

// record merges this run's flags into what earlier runs recorded (a lane is replaced by name, the
// switches only turn on) and leaves the file alone, date included, when nothing changed. What a
// lane's row declares is not recorded: `upgrade` reads it from projects.json.
func record(o *Brain, now time.Time) (bool, error) {
	path := o.Brain + "/" + recordRel
	var old installRecord
	data, _ := os.ReadFile(path)
	if json.Unmarshal(data, &old) != nil {
		old = installRecord{} // an unreadable record is written again
	}
	r := old
	r.Version, r.LatestURL = o.Version, latestURL
	r.BinDir, r.Permissions = orElse(o.BinDir, old.BinDir), orElse(o.Permissions, old.Permissions)
	r.WithJD, r.WithPlugins = o.JudgmentDay || old.WithJD, o.ReviewPlugins || old.WithPlugins
	if o.Lane != "" {
		r.Lanes = slices.DeleteFunc(slices.Clone(old.Lanes), func(l laneRecord) bool { return l.Lane == o.Lane })
		r.Lanes = append(r.Lanes, laneRecord{o.Lane, o.Repo, o.Base})
	}
	if reflect.DeepEqual(r, old) {
		return false, nil
	}
	r.Date = now.UTC().Format("2006-01-02T15:04:05Z")
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		return false, err
	}
	return write(path, out.Bytes(), false)
}
