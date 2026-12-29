package invokers

import (
	"encoding/json"
	"net/http"
	neturl "net/url"
	"os"
	"strconv"
	"strings"

	"hwcore/internal/engramhealth"
)

// engramServeURL is engram_serve_url.
func (c *Ctx) engramServeURL() string {
	if v := c.get("HW_ENGRAM_URL"); v != "" {
		return v
	}
	return "http://127.0.0.1:" + c.or("ENGRAM_PORT", "7437")
}

// engramStoreDir is engram_store_dir: the store an `engram mcp` from this
// environment opens.
func (c *Ctx) engramStoreDir() string {
	d := c.get("ENGRAM_DATA_DIR")
	if strings.TrimSpace(d) != "" {
		return d
	}
	return c.get("HOME") + "/.engram"
}

// engramGet is `curl -sf` of the serve under the shared budget (HW_ENGRAM_HEALTH_TIMEOUT, default 10 s) and its one retry.
func (c *Ctx) engramGet(url string) engramhealth.Result {
	return engramhealth.Get(url, engramhealth.Budget(c.get("HW_ENGRAM_HEALTH_TIMEOUT")))
}

// engramVerdict returns 0 for this store, 2 for another store, and 3 when
// unverifiable. Only a failed health request counts as unanswered; a serve
// that answered but cannot be identified must not authorize a fallback.
func (c *Ctx) engramVerdict(url string) (verdict string, rc int, unanswered bool) {
	dir := c.engramStoreDir()
	want := ""
	if b, err := os.ReadFile(dir + "/.instance-id"); err == nil {
		want = strings.Join(strings.Fields(string(b)), "")
	}
	probe := c.engramGet(url + "/health")
	if !probe.OK {
		return engramhealth.Refusal(url, probe), 3, true
	}
	health := probe.Body
	got := ""
	var h map[string]any
	if json.Unmarshal([]byte(health), &h) == nil {
		if v, ok := h["instance_id"]; ok && v != nil && v != false {
			got = jqRawString(v)
		}
	}
	switch {
	case want == "":
		return "cannot prove the serve at " + url + " is this store: " + dir + "/.instance-id is missing", 3, false
	case got == "":
		return "cannot prove the serve at " + url + " is this store: its /health names no instance_id", 3, false
	case got != want:
		return "FOREIGN engram serve at " + url + ": instance " + got + ", but this store (" + dir + ") is instance " + want + " — a serve started under another HOME or ENGRAM_DATA_DIR holds the port", 2, false
	}
	return "engram serve at " + url + " is this store (" + dir + ", instance " + got + ")", 0, false
}

// engramObservationProject is engram_observation_project: the project of a live
// observation, or "" when engram has none (404). unread is why it could not be asked: any other failure is no answer.
func (c *Ctx) engramObservationProject(id, url string) (project, unread string) {
	body := c.engramGet(url + "/observations/" + id)
	if body.Status == http.StatusNotFound {
		return "", ""
	}
	if !body.OK {
		return "", engramhealth.Refusal(url, body)
	}
	var o map[string]any
	if json.Unmarshal([]byte(body.Body), &o) != nil {
		return "", "the serve at " + url + " answered something that is not an observation"
	}
	if v, ok := o["project"]; ok && v != nil && v != false {
		return jqRawString(v), ""
	}
	return "", ""
}

// engramSavedIDs is the ids of the observations saved under topic_key
// <lane>/<task>/findings or <lane>/<task>/open-questions in project: the
// search is fuzzy, so each row is held to the exact key and project. unread is why a search could not be read.
func (c *Ctx) engramSavedIDs(url, project, lane, task string) (ids []string, unread string) {
	for _, suffix := range []string{"findings", "open-questions"} {
		key := lane + "/" + task + "/" + suffix
		r := c.engramGet(url + "/search?q=" + neturl.QueryEscape(key) + "&limit=50&project=" + neturl.QueryEscape(project))
		if !r.OK {
			unread = engramhealth.Refusal(url, r)
			continue
		}
		var rows []struct {
			ID       int    `json:"id"`
			Project  string `json:"project"`
			TopicKey string `json:"topic_key"`
		}
		if json.Unmarshal([]byte(r.Body), &rows) != nil {
			unread = "the serve at " + url + " answered something that is not a list"
			continue
		}
		for _, row := range rows {
			if row.TopicKey == key && row.Project == project {
				ids = append(ids, strconv.Itoa(row.ID))
			}
		}
	}
	return ids, unread
}
