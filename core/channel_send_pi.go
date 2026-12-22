package main

// THE RECEIPT OF A PI SESSION. A pi session records no source for a user message, so text found in it (even the transport's own
// `<hc from=…>` wrapper) proves nothing: a person can paste it. Both adapters take offers over a private
// PID-named socket. A brainer proves admission with its durable inbox entry; an executor proves landing
// with the custom message Pi committed to the session. Both bind that evidence to the offer ID.
//
// `<outbox>/<envelope>.offer` is the sender's half, written before anything leaves: `id=` with `session=`/`pid=` of the adapter it
// was offered to, or no session when it was typed into a program that keeps no receipt. A sender that dies leaves it behind, so the next pass knows the send began, and to whom.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// deliveryOfferEnv names the offer file to channel-send; unset for a message no outbox keeps.
const deliveryOfferEnv = "HW_DELIVERY_OFFER"

// Owned report replay permits a Pi adapter handoff, never typed delivery.
const deliveryPiRequiredEnv = "HW_DELIVERY_PI_REQUIRED"

type piOffer struct {
	id, session, pid string
	typedPi          bool
}

// readPiOffer is the recorded offer, empty when there is none (or it names no adapter).
func readPiOffer(path string) piOffer {
	return piOffer{doneFirstKey(path, "id"), doneFirstKey(path, "session"), doneFirstKey(path, "pid"), doneFirstKey(path, "typed_pi") == "true"}
}

// landed is the receipt read from the receiver's own session file: the entry its adapter wrote for this id.
func (o piOffer) landed() bool { return o.received(nil) }

// received can additionally bind the adapter's receipt to the precise report
// payload. A matching transport ID alone is not evidence for an owned record.
func (o piOffer) received(matches func(string) bool) bool {
	if o.id == "" || o.session == "" {
		return false
	}
	f, err := os.Open(o.session)
	if err != nil {
		return false
	}
	defer f.Close()
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		if bytes.Contains(line, []byte(o.id)) {
			var e struct {
				Type       string              `json:"type"`
				CustomType string              `json:"customType"`
				Content    string              `json:"content"`
				Details    struct{ ID string } `json:"details"`
				Data       struct {
					ID   string `json:"id"`
					Text string `json:"text"`
				} `json:"data"`
			}
			if json.Unmarshal(line, &e) == nil && e.CustomType == "hw-delivery" {
				// The executor receipt is the message itself. The brainer can also
				// acknowledge its durable inbox entry before putting it in context.
				if e.Type == "custom_message" && e.Details.ID == o.id {
					return matches == nil || matches(e.Content)
				}
				if e.Type == "custom" && e.Data.ID == o.id {
					return matches == nil || matches(e.Data.Text)
				}
			}
		}
		if err != nil {
			return false
		}
	}
}

// hcRunsPi: the terminal was launched as a pi, or hc sees one in it. Neither a Claude child's transcript nor generic turn movement proves a Pi report.
func hcRunsPi(m jmap) bool {
	argv, _ := m["argv"].([]any)
	app, _ := bjGet(m, "status", "app").(string)
	return app == "pi" || piArgvSession(argv) != ""
}

// piAdapter dials the adapter of terminal m (as hc reports it) and checks who answers: the socket is named by the pid hc reports for the terminal, in
// a directory only this user can write, and the hello must name that pid and that terminal. No conn: no such adapter, or (busy) one
// that is alive and does not speak, to which nothing may be typed.
func piAdapter(m jmap, isReport bool) (conn net.Conn, r *bufio.Reader, o piOffer, busy bool) {
	if m == nil || hcStr(m, "state") != "live" {
		return nil, nil, o, false
	}
	dir := "/tmp/hw-pi-" + strconv.Itoa(os.Getuid())
	st, err := os.Lstat(dir) // 0700 and reachable below: it is this user's
	if err != nil || !st.IsDir() || st.Mode().Perm() != 0o700 {
		return nil, nil, o, false
	}
	fg, _ := m["foreground"].(jmap)
	suffixes := []string{".sock"}
	if isReport {
		suffixes = append(suffixes, "-report.sock")
	}
	for _, pid := range []string{bjRaw(m["pid"]), bjRaw(fg["pid"])} {
		if !allDigits(pid) {
			continue
		}
		for _, suffix := range suffixes {
			c, err := net.DialTimeout("unix", dir+"/"+pid+suffix, time.Second)
			if err != nil {
				continue
			}
			c.SetDeadline(time.Now().Add(3 * time.Second))
			br := bufio.NewReader(c)
			line, err := br.ReadBytes('\n')
			var hello struct {
				Pid      int    `json:"pid"`
				Terminal string `json:"terminal"`
				Session  string `json:"session"`
			}
			if err == nil && json.Unmarshal(line, &hello) == nil && strconv.Itoa(hello.Pid) == pid &&
				hello.Terminal == hcStr(m, "address") && strings.HasPrefix(hello.Session, "/") && !strings.ContainsAny(hello.Session, "\r\n") {
				return c, br, piOffer{session: hello.Session, pid: pid}, false
			}
			c.Close()
			busy = busy || err != nil
		}
		if bjRaw(fg["pid"]) == pid { // the launcher and foreground can be the same PID
			break
		}
	}
	return nil, nil, o, busy
}

// recordOffer writes the sender's half. A send whose beginning cannot be recorded is not made.
func (c *chanSend) recordOffer(o piOffer) {
	path := c.getenv(deliveryOfferEnv)
	if path == "" {
		return
	}
	tmp := path + ".tmp"
	body := "id=" + o.id + "\nsession=" + o.session + "\npid=" + o.pid + "\n"
	if o.typedPi {
		body += "typed_pi=true\n"
	}
	err := os.WriteFile(tmp, []byte(body), 0o600)
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		c.die("could not record that the send began (" + err.Error() + "). NOTHING was sent.")
	}
}

// forgetOffer withdraws the record of a send that provably did not happen.
func (c *chanSend) forgetOffer() {
	if path := c.getenv(deliveryOfferEnv); path != "" {
		os.Remove(path)
	}
}

// handToPi gives the message to the receiver's pi adapter. True: delivered, proven by the receiver. False: no adapter answers and
// nothing was ever handed to one, so the message may be typed. Anything uncertain exits 5, and the same offer may be made again.
func (c *chanSend) handToPi(term jmap, old piOffer) bool {
	text := c.message
	if from := c.getenv("HC_TERMINAL_ID"); from != "" { // who speaks, as hc writes it on what it types
		text = `<hc from="` + from + `">` + text + `</hc>`
	}
	if old.landed() {
		c.setSent(csSent)
		c.printf("channel-send: delivery PROVEN: pi session %s already holds it\n", old.session)
		return true
	}
	conn, r, offer, busy := piAdapter(term, c.isReport)
	if conn != nil {
		defer conn.Close()
	}
	if pid, _ := strconv.Atoi(old.pid); old.session != "" && old.pid != offer.pid && pid > 0 && t3PidAlive(pid) {
		c.die("this report was already handed to the pi adapter of pid " + old.pid + ", which is alive and may still take it, so sending it elsewhere could deliver it twice. NOTHING was sent; the same offer is made again later.")
	}
	if busy && conn == nil { // as with a dialog, nothing was sent and it clears by itself: done-invoker queues its report and a flush delivers it
		c.printf("channel-send: the pi adapter of %s is there and does not answer (its process is busy). NOTHING was sent.\n", c.tgt)
		c.exit(7)
	}
	if conn == nil {
		if old.id != "" && old.session != "" {
			c.settlePi = &csSettlePi{old.id, old.session, text}
		}
		return false
	}
	if offer.id = old.id; old.session == "" { // what was typed has no receipt, so it never shares an id with an offer
		offer.id = newPiSessionID()
		if notice := c.turnNotice; notice != nil {
			offer.id = assignmentDigest(notice.Lane + "/" + notice.Key)[:36] // the receiver deduplicates this native offer by id
		}
	}
	c.settlePi = &csSettlePi{offer.id, offer.session, text}
	body, _ := json.Marshal(map[string]string{"id": offer.id, "text": text})
	proofMS := c.hcProofMS()
	c.recordOffer(offer)
	received := c.settlePi.landed
	if c.turnNotice != nil { // its id is the generation key: the copy the receiver kept counts even if the wording changed
		c.settleNoticeOffer = offer
		received = offer.landed
	}
	c.setSent(csInflight)
	deadline := time.Now().Add(time.Duration(proofMS) * time.Millisecond)
	conn.SetDeadline(deadline)
	conn.Write(append(body, '\n')) // a failed write is an unanswered offer: the read says so
	line, _ := r.ReadBytes('\n')
	var answer struct {
		ID, Refused string
		Accepted    bool
	}
	json.Unmarshal(line, &answer)
	landed := received()
	// The installed Pi SDK can expose a custom message in memory before a
	// fresh session has its first on-disk transcript. An ACK is a hint to
	// read that receipt, not permission to shorten the proof window.
	if answer.ID == offer.id && answer.Accepted {
		for remaining := time.Until(deadline); !landed && remaining > 0; remaining = time.Until(deadline) {
			c.sleep(min(remaining.Seconds(), 0.05))
			landed = received()
		}
	}
	switch {
	case landed:
		c.setSent(csSent)
		c.printf("channel-send: delivery PROVEN: the pi adapter of %s wrote it in session %s\n", c.tgt, offer.session)
		return true
	case answer.ID == offer.id && answer.Refused != "":
		c.setSent(csNotSent)
		c.forgetOffer()
		c.die(fmt.Sprintf("the pi adapter of %s refused the message (%s). NOTHING was delivered.", c.tgt, answer.Refused))
	}
	c.printf("channel-send: the pi adapter of %s took the connection and gave no receipt within %dms: UNCONFIRMED. The same report can be offered again under its id without a second copy (`hw outbox flush`).\n", c.tgt, proofMS)
	c.exit(5)
	return false
}
