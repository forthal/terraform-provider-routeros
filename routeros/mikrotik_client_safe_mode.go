package routeros

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-routeros/routeros/v3"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

const (
	// safeModeWrites is how many writes share one check. RouterOS turns Safe Mode off at the 101st change and keeps
	// all of them. One write can be several changes, and those of other people count, too.
	safeModeWrites = 50
	// safeModeMinTimeout leaves time for the writes and the check before safeModeTimes.margin.
	safeModeMinTimeout = 30
)

// safeModeTimes are measured on a hAP ax3 with RouterOS 7.25.3 (ADR-0006).
type safeModeTimes struct {
	timeout time.Duration // safe_mode_timeout: the job on the router undoes the changes after it
	settle  time.Duration // from the last write to the check: a firewall rule works up to 1.0 s after the answer
	join    time.Duration // how long a group takes more writes
	margin  time.Duration // from the end of the check to the job
	hold    time.Duration // how long to wait for the end of somebody else's Safe Mode
	back    time.Duration // how long to wait for the router after the undo
	dial    time.Duration // one try to connect
	pause   time.Duration // between two tries
}

func newSafeModeTimes(timeout time.Duration) safeModeTimes {
	return safeModeTimes{
		timeout: timeout,
		settle:  1500 * time.Millisecond,
		join:    3 * time.Second,
		margin:  10 * time.Second,
		hold:    30 * time.Second,
		back:    time.Minute,
		dial:    5 * time.Second,
		pause:   200 * time.Millisecond,
	}
}

// safeModeClient is the client of the API with safe_mode (ADR-0006). It puts the writes that come at the same time
// into a group. A group has a connection of its own, which takes Safe Mode, starts a job on the router that undoes
// the changes after safe_mode_timeout, and sends the writes. If a new connection then works, the changes are kept.
// If not, they are undone, and each of the writes returns an error.
//
// Reads go through the client under it, at once.
type safeModeClient struct {
	*ApiClient
	times safeModeTimes

	mu      sync.Mutex
	waiting []*safeModeWrite
	arrived chan struct{} // has a token after a write came
	group   chan struct{} // closed at the end of the group that runs, nil without one
	undone  time.Time     // the end of the last group that failed

	// Only the group that runs uses these: the connection of the last check, for the next group.
	spare      *safeModeSession
	spareSince time.Time
}

// safeModeWrite is one write that waits for its group.
type safeModeWrite struct {
	method crudMethod
	url    *URL
	item   MikrotikItem
	result interface{}

	after  *safeModeWrite // the one of SendInOrder before it: it is not sent if that has failed
	before *MikrotikItem  // the item before the write, empty without one, nil if that is not known
	noUndo bool           // the history of the router has no undo for it, or for a part of it
	silent bool           // the history has nothing of it: mostly a write that changes nothing
	kept   string         // what the router has not undone, for the error
	err    error
	done   chan error
}

// safeModeSession is a connection to the API that does not connect again by itself: the end of the session is the
// end of its Safe Mode.
type safeModeSession struct {
	*ApiClient
	login string // the id of the session in /system/script/job

	job      string    // the id of the job that undoes the changes
	started  time.Time // when Safe Mode was taken
	deadline time.Time // when the job acts, at the earliest
	history  uint64    // the number of the last change in the history that the provider has read
	counts   bool      // the provider could read the history before the first write
	changes  int       // since Safe Mode was taken, of everybody
	late     string    // says that a write got no answer because safe_mode_timeout is too short for it

	orders map[string]*MikrotikItem // the order of each menu before the first move of this group
}

// safeModeError is what a write returns if it was not made, or undone. It does not wrap the error behind it: callers
// that wait after a request without an answer, because the router may have carried it out, must not do so here.
type safeModeError struct {
	text   string
	cause  bool // one of the writes of the group is the cause
	undone bool // the router has ended the undo
}

func (e safeModeError) Error() string { return "Safe Mode: " + e.text }

func newSafeModeError(format string, args ...any) error {
	return safeModeError{text: fmt.Sprintf(format, args...)}
}

// safeModeCause returns the text of an error of a connection. sessionEnded looks for these words.
func safeModeCause(err error) string {
	return strings.NewReplacer(context.DeadlineExceeded.Error(), "no answer in time",
		"Session closed", "the session was closed", "action timed out - try again", "no answer in time, try again").
		Replace(err.Error())
}

func newSafeModeClient(c *ApiClient, timeout time.Duration) *safeModeClient {
	return &safeModeClient{ApiClient: c, times: newSafeModeTimes(timeout), arrived: make(chan struct{}, 1)}
}

func (c *safeModeClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if !isWrite(method, url) {
		return c.read(method, url, item, result)
	}
	if !safeModeUndoes(url.Path) {
		return c.ApiClient.SendRequest(method, url, item, result)
	}
	w := &safeModeWrite{method: method, url: url, item: item, result: result, done: make(chan error, 1)}
	c.queue(w)
	return <-w.done
}

// SendInOrder makes the writes one after another, up to the first that fails, and returns how many were made. They wait
// together, so they need a check for 50 changes and not one each.
func (c *safeModeClient) SendInOrder(method crudMethod, url *URL, items []MikrotikItem) (made int, err error) {
	writes := make([]*safeModeWrite, len(items))
	for i, item := range items {
		writes[i] = &safeModeWrite{method: method, url: url, item: item, done: make(chan error, 1)}
		if i > 0 {
			writes[i].after = writes[i-1]
		}
	}
	c.queue(writes...)
	for _, w := range writes {
		if e := <-w.done; err == nil && e != nil {
			err = e
		} else if err == nil {
			made++
		}
	}
	return made, err
}

// queue gives the writes to the group that runs, or starts one.
func (c *safeModeClient) queue(writes ...*safeModeWrite) {
	c.mu.Lock()
	c.waiting = append(c.waiting, writes...)
	if c.group == nil {
		c.group = make(chan struct{})
		go c.serve()
	}
	c.mu.Unlock()
	select {
	case c.arrived <- struct{}{}:
	default:
	}
}

// dropFollowers answers the writes that come after one that has failed (SendInOrder), and tells whether others wait.
func (c *safeModeClient) dropFollowers() (waiting bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var stay []*safeModeWrite
	for _, w := range c.waiting {
		if w.after == nil || w.after.err == nil {
			stay = append(stay, w)
			continue
		}
		w.err = newSafeModeError("not sent, because the change before it failed")
		w.done <- w.err
	}
	c.waiting = stay
	return len(stay) > 0
}

// safeModeUndoes is false for the menus of which RouterOS puts nothing back: files and certificates. Safe Mode would
// only cost time there, and the error would promise an undo that does not come.
func safeModeUndoes(path string) bool {
	menu, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	return menu != "file" && menu != "certificate"
}

// read tries once more after a request without an answer if a group of writes cut the provider off meanwhile. An error
// would fail a resource that has nothing to do with it, and taint one that was just created.
func (c *safeModeClient) read(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	start := time.Now()
	err := c.ApiClient.SendRequest(method, url, item, result)
	if err == nil || !noAnswer(err) || !c.undoneSince(start) {
		return err
	}
	return c.ApiClient.SendRequest(method, url, item, result)
}

// undoneSince waits for the group that runs, and tells whether one has failed since start.
func (c *safeModeClient) undoneSince(start time.Time) bool {
	c.mu.Lock()
	group := c.group
	c.mu.Unlock()
	if group != nil {
		<-group
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.undone.After(start)
}

// serve runs one group after the other until no write waits.
func (c *safeModeClient) serve() {
	for {
		undone := c.runGroup()

		c.mu.Lock()
		if undone {
			c.undone = time.Now()
		}
		close(c.group)
		if len(c.waiting) == 0 {
			c.group = nil
			c.mu.Unlock()
			return
		}
		c.group = make(chan struct{})
		c.mu.Unlock()
	}
}

// next returns the write that waits longest, or the next one that comes before the time is over, or nil.
func (c *safeModeClient) next(until time.Time) *safeModeWrite {
	timer := time.NewTimer(time.Until(until))
	defer timer.Stop()
	for {
		c.mu.Lock()
		if len(c.waiting) > 0 {
			w := c.waiting[0]
			c.waiting = c.waiting[1:]
			c.mu.Unlock()
			return w
		}
		c.mu.Unlock()
		select {
		case <-c.arrived:
		case <-timer.C:
			return nil
		}
	}
}

// runGroup makes the writes that wait and those that come soon after, and returns their results. undone is false if
// the router has kept the changes, or got none.
func (c *safeModeClient) runGroup() (undone bool) {
	if !c.dropFollowers() {
		return false
	}
	s, err := c.open()
	if err != nil {
		c.mu.Lock()
		failed := c.waiting
		c.waiting = nil
		c.mu.Unlock()
		for _, w := range failed {
			w.done <- err
		}
		return false
	}

	var writes []*safeModeWrite
	last := time.Now()
	for w := c.next(last); w != nil; w = c.next(last.Add(c.times.settle)) {
		c.write(s, w)
		writes = append(writes, w)
		last = time.Now()
		if w.err != nil {
			c.dropFollowers()
		}
		if s.broken != nil || len(writes) == safeModeWrites || s.changes >= safeModeWrites ||
			last.Sub(s.started) >= c.times.join {
			break
		}
	}

	err = c.confirm(s, writes, last)
	for _, w := range writes { // before the first of them returns: its resource could be read or written again
		w.kept = c.keptByRouter(err, w)
	}
	for _, w := range writes {
		var refused *routeros.DeviceError
		if err != nil && !errors.As(w.err, &refused) { // the reason of the router is worth more
			w.err = c.writeError(err, w, writes)
		}
		w.done <- w.err
	}
	if err != nil {
		ColorizedMessage(c.ctx, WARN, err.Error())
	}
	return err != nil
}

// checkBy is when the check has to be over.
func (c *safeModeClient) checkBy(s *safeModeSession) time.Time {
	return s.deadline.Add(-c.times.margin)
}

// connect opens a new connection, logs in and reads.
func (c *safeModeClient) connect(timeout time.Duration) (*safeModeSession, error) {
	s := &safeModeSession{ApiClient: &ApiClient{
		ctx: c.ctx, HostURL: c.HostURL, Username: c.Username, Password: c.Password, Transport: c.Transport,
		extra: c.extra, timeout: timeout, useTLS: c.useTLS, tlsConf: c.tlsConf, single: true,
	}}
	if err := s.connect(); err != nil {
		return nil, err
	}
	if _, err := s.do(timeout, "/system/identity/print"); err != nil {
		s.reset()
		return nil, err
	}
	return s, nil
}

// do sends a command that is not logged.
func (s *safeModeSession) do(timeout time.Duration, words ...string) (*routeros.Reply, error) {
	s.timeout = timeout
	return s.run(words)
}

// reset ends the connection with a reset, which throws away what this computer has not delivered. A write that is stuck
// in it would otherwise still be on its way. Behind a proxy or a tunnel that is not enough: see waitForUndo.
func (s *safeModeSession) reset() {
	conn := s.conn
	if t, ok := conn.(*tls.Conn); ok {
		conn = t.NetConn()
	}
	if t, ok := conn.(*net.TCPConn); ok {
		_ = t.SetLinger(0)
	}
	_ = conn.Close()
}

// safeModeState is what /safe-mode/print shows.
type safeModeState struct {
	enabled bool   // changes are undone at the end of the session that holds it
	current bool   // this session holds it, also if RouterOS has turned it off
	holder  string // the user, and the kind of session
}

func (s *safeModeSession) state(timeout time.Duration) (state safeModeState, err error) {
	reply, err := s.do(timeout, "/safe-mode/print")
	if err != nil || len(reply.Re) == 0 {
		return state, err
	}
	row := reply.Re[0].Map
	state.enabled, state.current = BoolFromMikrotikJSON(row["enabled"]), BoolFromMikrotikJSON(row["current"])
	state.holder = fmt.Sprintf("the user %q (%s)", row["user"], row["owner"])
	return state, nil
}

// open returns a session that holds Safe Mode, with the job that ends it. Nothing is written before.
func (c *safeModeClient) open() (*safeModeSession, error) {
	s, err := c.take()
	if err != nil {
		return nil, err
	}
	s.started, s.history, s.counts, s.changes, s.orders = time.Now(), 0, false, 0, map[string]*MikrotikItem{}
	if err := c.startJob(s); err != nil {
		_ = s.Close() // which ends Safe Mode
		return nil, newSafeModeError("nothing was written, because RouterOS did not start the job that would undo it: %s",
			safeModeCause(err))
	}
	_, err = s.newChanges(c.times.dial) // which are all old
	s.counts = err == nil
	return s, nil
}

// take returns a session that has taken Safe Mode. It never takes over that of somebody else: RouterOS then answers
// without ret=true, and without an error.
func (c *safeModeClient) take() (*safeModeSession, error) {
	const nothing = "nothing was written, because "
	s := c.spare
	c.spare = nil
	if s != nil && time.Since(c.spareSince) > c.times.hold { // it may be dead by now, which only a timeout would show
		_ = s.Close()
		s = nil
	}
	reused := s != nil
	for start := time.Now(); ; time.Sleep(c.times.pause) {
		if s == nil {
			var err error
			if s, err = c.connect(c.timeout); err != nil {
				return nil, newSafeModeError(nothing+"the provider could not connect to the router: %s", safeModeCause(err))
			}
		}
		reply, err := s.do(c.times.dial, "/safe-mode/take")
		if s.broken != nil && reused {
			s.reset()
			s, reused = nil, false
			continue
		}
		if err != nil {
			s.reset()
			return nil, newSafeModeError(nothing+"RouterOS did not turn on Safe Mode: %s", safeModeCause(err))
		}
		if BoolFromMikrotikJSON(reply.Done.Map["ret"]) {
			return s, nil
		}
		if time.Since(start) < c.times.hold {
			continue
		}
		holder := "somebody else"
		if state, err := s.state(c.times.dial); err == nil && state.enabled {
			holder = state.holder
		}
		_ = s.Close()
		return nil, newSafeModeError(nothing+"%s has held Safe Mode on the router for %v. The provider does not end "+
			"the Safe Mode of others: end it there, and apply again", holder, c.times.hold)
	}
}

// startJob starts a job on the router that ends the session after the timeout, and so undoes the changes. The router
// itself notices only after a quarter of an hour or more that a connection is cut. The job outlives the session. It ends
// the session and not only its Safe Mode: a write that is stuck in the connection arrives when the undo has removed the
// rule in its way, and the session would carry it out, for good.
func (c *safeModeClient) startJob(s *safeModeSession) error {
	if s.login == "" {
		login, err := s.findLogin(c.times.dial)
		if err != nil {
			return err
		}
		s.login = login
	}
	s.deadline = time.Now().Add(c.times.timeout)
	reply, err := s.do(c.times.dial, "/execute", fmt.Sprintf(
		"=script=:delay %ds; :if ([:len [/system script job find where .id=%s]] > 0) do={/system script job remove %s}",
		int((c.times.timeout+time.Second-1)/time.Second), s.login, s.login))
	if err != nil {
		return err
	}
	if s.job = reply.Done.Map["ret"]; s.job == "" {
		return errors.New("no id in the answer")
	}
	return nil
}

// findLogin returns the id of the session in /system/script/job. A command has that of its session as its parent, and
// the command that asks is always in the list. One that other sessions run is there only sometimes, or has the same
// id each time.
func (s *safeModeSession) findLogin(timeout time.Duration) (string, error) {
	var logins, before []string
	for start := time.Now(); time.Since(start) < timeout; {
		reply, err := s.do(timeout, "/system/script/job/print", "=.proplist=.id,parent", "?type=command")
		if err != nil {
			return "", err
		}
		var parents, commands []string
		for _, re := range reply.Re {
			id, parent := re.Map[Id.String()], re.Map["parent"]
			if commands = append(commands, id); parent != "" && !slices.Contains(before, id) {
				parents = append(parents, parent)
			}
		}
		if before == nil {
			logins = parents
		} else {
			logins = slices.DeleteFunc(logins, func(login string) bool { return !slices.Contains(parents, login) })
		}
		slices.Sort(logins)
		switch logins = slices.Compact(logins); len(logins) {
		case 0:
			return "", errors.New("the session is not in /system/script/job")
		case 1:
			return logins[0], nil
		}
		before = commands
	}
	return "", errors.New("the session was not found in /system/script/job")
}

// write sends a write, and looks whether the router can undo it.
func (c *safeModeClient) write(s *safeModeSession, w *safeModeWrite) {
	if w.method != crudCreate {
		if before, ok := s.orders[w.url.Path]; ok && w.method == crudMove {
			w.before = before
		} else if w.before = c.look(s, w); w.method == crudMove {
			s.orders[w.url.Path] = w.before
		}
		if s.broken != nil { // the write is not sent any more
			w.err = s.broken
			return
		}
	}
	left := max(time.Until(c.checkBy(s))-c.times.settle-c.times.dial, c.times.pause)
	s.timeout = min(c.timeout, left)
	if w.err = s.SendRequest(w.method, w.url, w.item, w.result); s.broken != nil {
		var netErr net.Error
		if left < c.timeout && errors.As(s.broken, &netErr) && netErr.Timeout() {
			s.late = fmt.Sprintf("the router did not answer the change in the %v that safe_mode_timeout leaves for it",
				left.Round(100*time.Millisecond))
		}
		return
	}
	w.noUndo = w.err == nil // as far as the provider knows
	if !s.counts {
		s.changes = safeModeWrites
		return
	}
	end := time.Now().Add(c.times.dial) // for both requests
	ids, err := s.newChanges(c.times.dial)
	if err != nil {
		s.changes = safeModeWrites // nobody knows how many there are: the group ends before they are too many
		return
	}
	s.changes += len(ids)
	if w.silent = len(ids) == 0; w.silent {
		return
	}
	if undo, err := s.undoOf(ids, max(time.Until(end), c.times.pause)); err == nil {
		w.noUndo = len(undo) < len(ids) || slices.Contains(undo, "")
	}
}

// newChanges returns the .id of the changes in the history after the last one that the provider has read. RouterOS is
// not asked for them, because it compares .id as text: *10 is not after *F, and *2 to *F are after *10. The history has
// the last 100 changes.
func (s *safeModeSession) newChanges(timeout time.Duration) (ids []string, err error) {
	reply, err := s.do(timeout, "/system/history/print", "=.proplist=.id")
	if err != nil {
		return nil, err
	}
	last := s.history
	for _, re := range reply.Re {
		id := re.Map[Id.String()]
		n, err := strconv.ParseUint(strings.TrimPrefix(id, "*"), 16, 64)
		if err != nil {
			return nil, err
		}
		if n > last {
			ids = append(ids, id)
			s.history = max(s.history, n)
		}
	}
	return ids, nil
}

// undoOf returns the undo of these changes. That of older ones is not read: it can be long, such as the source of a
// script, and if the answer takes too long, the router undoes the group.
func (s *safeModeSession) undoOf(ids []string, timeout time.Duration) (undo []string, err error) {
	words := []string{"/system/history/print", "=.proplist=.id,undo"}
	for i, id := range ids {
		words = append(words, "?.id="+id)
		if i > 0 {
			words = append(words, "?#|") // this one or one of those before
		}
	}
	reply, err := s.do(timeout, words...)
	if err != nil {
		return nil, err
	}
	for _, re := range reply.Re {
		undo = append(undo, re.Map["undo"])
	}
	return undo, nil
}

// look reads the item of a write, or the ids of the menu for a move. It returns an empty one if the router has none, and
// nil if that is not known.
func (c *safeModeClient) look(s *safeModeSession, w *safeModeWrite) *MikrotikItem {
	id := w.item[Id.String()]
	switch w.method {
	case crudMove:
		reply, err := s.do(c.times.dial, w.url.Path+"/print", "=.proplist=.id")
		if err != nil {
			return nil
		}
		ids := make([]string, len(reply.Re))
		for i, re := range reply.Re {
			ids[i] = re.Map[Id.String()]
		}
		return &MikrotikItem{"numbers": strings.Join(ids, ",")}
	case crudCreate:
		if res, ok := w.result.(*MikrotikItem); ok {
			id = (*res)["ret"]
		}
		if id == "" {
			return nil
		}
	case crudDelete:
		if len(w.url.Query) != 1 || !strings.HasPrefix(w.url.Query[0], "=.id=") {
			return nil
		}
		id = strings.TrimPrefix(w.url.Query[0], "=.id=")
	case crudUpdate, crudPost: // of an item, or of a menu with settings
		if w.item["numbers"] != "" {
			return nil
		}
	default:
		return nil
	}
	words := []string{w.url.Path + "/print"}
	if id != "" {
		words = append(words, "?.id="+id)
	}
	reply, err := s.do(c.times.dial, words...)
	if err != nil || len(reply.Re) > 1 {
		return nil
	}
	item := MikrotikItem{}
	if len(reply.Re) == 1 {
		item = reply.Re[0].Map
	}
	return &item
}

// keptByRouter compares the item of a write with that from before, after the undo, and returns what to say of the
// changes that are still there. The history does not tell: RouterOS puts back much that has no undo there, and does not
// put back a field that had no value, although the undo has the other fields.
func (c *safeModeClient) keptByRouter(err error, w *safeModeWrite) string {
	var e safeModeError
	if !errors.As(err, &e) || !e.cause || w.err != nil && !noAnswer(w.err) {
		return ""
	}
	var after *MikrotikItem
	if e.undone && c.spare != nil {
		after = c.look(c.spare, w)
		if c.spare.broken != nil {
			c.dropSpare()
		}
	}
	unsure := ""
	if w.noUndo {
		unsure = fmt.Sprintf(". RouterOS may have no undo for %s, though: look whether this change is still on the router", w)
	}
	switch {
	case after == nil || w.before == nil && w.method != crudCreate:
		return unsure
	case w.method == crudMove:
		if !sameOrder((*w.before)["numbers"], (*after)["numbers"]) {
			return fmt.Sprintf(". But RouterOS did not put back the order that %s changed", w)
		}
		return ""
	case w.method == crudCreate:
		if len(*after) > 0 {
			return fmt.Sprintf(". But what %s added is still on the router, and not in the state", w)
		}
		return ""
	case len(*w.before) > 0 && len(*after) == 0:
		return fmt.Sprintf(". But RouterOS did not put back what %s removed", w)
	}
	var kept, hidden []string
	for field, value := range w.item {
		field = strings.TrimPrefix(field, "!")
		was, had := (*w.before)[field]
		is, has := (*after)[field]
		if had && has && field == "timeout" && strings.HasSuffix(w.url.Path, "/firewall/address-list") {
			continue // it counts down by itself
		}
		if was != is {
			kept = append(kept, field)
		} else if !had && !has && value != "" {
			hidden = append(hidden, field)
		}
	}
	if len(kept) > 0 {
		slices.Sort(kept)
		return fmt.Sprintf(". But RouterOS did not undo %s of %s: the change is still on the router", strings.Join(kept, ", "), w)
	}
	if len(hidden) > 0 && !w.silent { // such as a password
		return unsure
	}
	return ""
}

// sameOrder compares the order of the ids that both lists have. Items that others add or remove do not matter.
func sameOrder(before, after string) bool {
	was, is := strings.Split(before, ","), strings.Split(after, ",")
	in := func(ids []string) map[string]bool {
		set := make(map[string]bool, len(ids))
		for _, id := range ids {
			set[id] = true
		}
		return set
	}
	hadBefore, hasAfter := in(was), in(is)
	was = slices.DeleteFunc(was, func(id string) bool { return !hasAfter[id] })
	is = slices.DeleteFunc(is, func(id string) bool { return !hadBefore[id] })
	return slices.Equal(was, is)
}

// confirm keeps the changes if the router can be reached with a new connection, and otherwise undoes them.
func (c *safeModeClient) confirm(s *safeModeSession, writes []*safeModeWrite, last time.Time) error {
	if s.broken != nil {
		what := "the connection to the router ended during the change"
		if s.late != "" {
			what = s.late
		}
		return c.undo(s, what, s.broken)
	}
	// Nothing to check if the router refused every write.
	if s.changes > 0 || slices.ContainsFunc(writes, func(w *safeModeWrite) bool { return w.err == nil }) {
		time.Sleep(time.Until(last.Add(c.times.settle)))
		fresh, err := c.reach(c.checkBy(s))
		if err != nil {
			return c.undo(s, "after the change the provider could not connect to the router again", err)
		}
		c.keepSpare(fresh)
	}
	return c.keep(s)
}

func (c *safeModeClient) keepSpare(s *safeModeSession) { c.spare, c.spareSince = s, time.Now() }

// reach connects to the router, and tries again until the time is over. A login that the router refuses is final:
// trying it again and again could look like an attack, and block the address of the provider.
func (c *safeModeClient) reach(until time.Time) (*safeModeSession, error) {
	for {
		s, err := c.connect(min(c.times.dial, max(time.Until(until), c.times.pause)))
		var refused *routeros.DeviceError
		if err == nil || errors.As(err, &refused) || time.Until(until) < c.times.pause {
			return s, err
		}
		time.Sleep(c.times.pause)
	}
}

// keep ends Safe Mode with the changes kept. The job goes last: if the connection is cut before, it still acts.
func (c *safeModeClient) keep(s *safeModeSession) error {
	state, err := s.state(c.times.dial)
	if err != nil {
		return c.undo(s, "the connection to the router ended after the change", err)
	}
	released := false
	if state.current && state.enabled {
		reply, err := s.do(c.times.margin-2*c.times.pause, "/safe-mode/release")
		if s.broken != nil {
			return c.lost(s, err)
		}
		if err != nil {
			return c.undo(s, "RouterOS did not release Safe Mode", err)
		}
		released = BoolFromMikrotikJSON(reply.Done.Map["ret"])
	}
	if !released {
		kept, err := c.turnedOff(s, c.times.hold)
		if err != nil {
			return c.lost(s, err)
		}
		if !kept {
			return c.ended(s)
		}
	}
	c.removeJob(s, s.job)
	if s.broken != nil && c.spare != nil {
		c.removeJob(c.spare, s.job)
	}
	_ = s.Close()
	return nil
}

// turnedOff tells why Safe Mode is not enabled any more although the session did not release it: true if RouterOS has
// turned it off after more than 100 changes, which it keeps, and false if another session has ended it.
//
// While another session or a job undoes the changes, the state is the same as after 100 changes: enabled=false with
// current=true. Only the end of the undo tells them apart: then current is false. RouterOS gives Safe Mode to another
// session only after that end, be it the spare one or one of somebody else: then enabled is true again, and current
// stays. Without either, the time has to do.
func (c *safeModeClient) turnedOff(s *safeModeSession, timeout time.Duration) (kept bool, err error) {
	for until := time.Now().Add(timeout); ; time.Sleep(c.times.pause) {
		over := time.Now().After(until) || c.spare != nil && c.spare.takeAndRelease(c.times.dial) == nil
		if c.spare != nil && c.spare.broken != nil {
			c.dropSpare()
		}
		state, err := s.state(c.times.dial)
		if err != nil || !state.current || state.enabled || over {
			return state.current, err
		}
	}
}

var errSafeModeHeld = errors.New("somebody still holds Safe Mode")

// takeAndRelease returns nil if RouterOS has given Safe Mode to the session, which it does only after the end of an
// undo. If it stays held by the session, the connection ends, and Safe Mode with it.
func (s *safeModeSession) takeAndRelease(timeout time.Duration) error {
	reply, err := s.do(timeout, "/safe-mode/take")
	if err != nil {
		return err
	}
	if !BoolFromMikrotikJSON(reply.Done.Map["ret"]) {
		return errSafeModeHeld
	}
	reply, err = s.do(timeout, "/safe-mode/release")
	if err == nil && !BoolFromMikrotikJSON(reply.Done.Map["ret"]) {
		err = errors.New("RouterOS did not release Safe Mode")
	}
	if err != nil {
		s.reset()
		s.broken = err
	}
	return nil
}

// lost is the error if the connection ends while the provider confirms the changes.
func (c *safeModeClient) lost(s *safeModeSession, cause error) error {
	c.dropSpare()
	text := "the connection to the router ended while the provider confirmed the change (" + safeModeCause(cause) + "), so "
	if err := c.drop(s); err != nil {
		text += "the provider cannot tell whether the router has kept it: " + safeModeCause(err)
	} else {
		text += "the router has kept it or not. The next plan shows it"
	}
	return newSafeModeError("%s", text)
}

// removeJob removes the job that would undo the changes. If that fails, the job finds no session and does nothing.
func (c *safeModeClient) removeJob(s *safeModeSession, job string) {
	if _, err := s.do(c.times.dial, "/system/script/job/remove", "=.id="+job); err != nil {
		ColorizedDebug(c.ctx, fmt.Sprintf("Safe Mode: removing the job %s: %v", job, err))
	}
}

func (c *safeModeClient) dropSpare() {
	if c.spare != nil {
		_ = c.spare.Close()
		c.spare = nil
	}
}

// ended is the error if this session does not hold Safe Mode any more. Another one of the same user can end it.
func (c *safeModeClient) ended(s *safeModeSession) error {
	c.removeJob(s, s.job)
	_ = s.Close()
	return newSafeModeError("somebody else ended the Safe Mode of the provider, so the router has kept the change or not. "+
		"The next plan shows it. Only a session of the same user can do that: give Terraform a user of its own, not %q", c.Username)
}

// undo has the router undo the changes, and returns the error of the writes. what and cause say why.
func (c *safeModeClient) undo(s *safeModeSession, what string, cause error) error {
	c.dropSpare()
	what += " (" + safeModeCause(cause) + "), so "
	if s.broken == nil {
		state, err := s.state(c.times.dial)
		switch {
		case err != nil:
		case !state.current:
			return c.ended(s)
		case !state.enabled:
			if kept, err := c.turnedOff(s, c.times.dial); err != nil {
				break
			} else if !kept {
				return c.ended(s)
			}
			c.removeJob(s, s.job)
			_ = s.Close()
			return safeModeError{text: what + "it should be undone. But RouterOS has kept it: it turns Safe Mode off after " +
				"100 changes, and those of others count, too", cause: true}
		default:
			// Its answer does not matter: drop waits for the end of the undo.
			_, _ = s.do(c.times.margin-2*time.Second, "/safe-mode/unroll")
		}
	}
	err := c.drop(s)
	var held safeModeError
	switch {
	case errors.Is(err, errSafeModeRestart):
		return safeModeError{text: what + "it should be undone. But the router restarted meanwhile, and RouterOS then keeps " +
			"the change. The next plan shows it", cause: true}
	case errors.As(err, &held):
		return safeModeError{text: what + "the router undoes it. The provider cannot tell whether that has ended: " + held.text,
			cause: true}
	case err != nil:
		return safeModeError{text: what + "the router undoes it. The provider still cannot connect: " + safeModeCause(err),
			cause: true}
	}
	return safeModeError{text: what + "the router undid it", cause: true, undone: true}
}

var errSafeModeRestart = errors.New("the router restarted")

// drop ends a session that may be cut off, and waits until the undo of its Safe Mode has ended. It returns an error if
// the provider cannot connect again.
func (c *safeModeClient) drop(s *safeModeSession) error {
	s.reset()
	for until := s.deadline.Add(c.times.back); ; time.Sleep(c.times.pause) {
		fresh, err := c.reach(until)
		if err != nil {
			return err
		}
		if fresh.startedAfter(s.started, c.times.dial) {
			c.keepSpare(fresh)
			return errSafeModeRestart // and another session or job may have the ids
		}
		err = c.waitForUndo(fresh, s)
		if err == nil && fresh.broken != nil { // RouterOS did not release the Safe Mode that showed the end
			if fresh, err = c.reach(until); err != nil {
				return err
			}
		}
		if err == nil { // otherwise the job may still have to act
			c.removeJob(fresh, s.job)
		}
		if fresh.broken == nil {
			c.keepSpare(fresh)
			return err
		}
		fresh.reset()
		if time.Now().After(until) {
			return err
		}
	}
}

// waitForUndo ends the session s on the router, which may not know yet that it has ended: a proxy, a tunnel or the
// network can keep it and the writes that are stuck in it. Then it takes Safe Mode: RouterOS gives it only after the
// undo. /safe-mode/print shows enabled=false up to a second before.
func (c *safeModeClient) waitForUndo(fresh, s *safeModeSession) error {
	until := time.Now().Add(c.times.hold)
	if _, err := fresh.do(c.times.dial, "/system/script/job/remove", "=.id="+s.login); fresh.broken != nil {
		return err
	} else if err != nil && !strings.Contains(err.Error(), "no such item") {
		until = s.deadline.Add(c.times.hold) // the job has to do it
	}
	for ; ; time.Sleep(c.times.pause) {
		err := fresh.takeAndRelease(c.times.dial)
		if err == nil {
			return nil
		}
		if !errors.Is(err, errSafeModeHeld) {
			return newSafeModeError("%s", safeModeCause(err))
		}
		if time.Now().After(until) {
			return newSafeModeError("Safe Mode is still held, by the provider or somebody else. Look at the router, and " +
				"apply again when it has ended")
		}
	}
}

// startedAfter tells whether the router started after t, by its uptime in whole seconds.
func (s *safeModeSession) startedAfter(t time.Time, timeout time.Duration) bool {
	reply, err := s.do(timeout, "/system/resource/print", "=.proplist=uptime")
	if err != nil || len(reply.Re) == 0 {
		return false
	}
	uptime, err := ParseDuration(reply.Re[0].Map["uptime"], time.Second)
	return err == nil && uptime+2*time.Second < time.Since(t)
}

// writeError returns the error of one write of a group: it names the others, and says what of this one the router has
// not undone.
func (c *safeModeClient) writeError(err error, w *safeModeWrite, writes []*safeModeWrite) error {
	var e safeModeError
	if !errors.As(err, &e) || !e.cause {
		return err
	}
	e.text += w.kept
	var names []string
	for i, other := range writes {
		if i == 0 || other.after != writes[i-1] { // those of SendInOrder are one to the user
			names = append(names, other.String())
		}
	}
	if len(names) > 1 {
		e.text += fmt.Sprintf(". These %d changes shared the check, one of them is the cause, and each gets this error: %s. "+
			"With terraform apply -parallelism=1 every change has its own check", len(writes), strings.Join(names, ", "))
	}
	return e
}

// String names a write as a command, without values that may be secret.
func (w *safeModeWrite) String() string {
	name := w.url.Path + apiMethodName[w.method]
	for _, field := range []string{Id.String(), KeyName, KeyComment} {
		if v := w.item[field]; v != "" {
			name += fmt.Sprintf(" %s=%q", field, maskValue(w.url.Path, field, v))
		}
	}
	for _, word := range w.url.Query {
		if id, ok := strings.CutPrefix(word, "=.id="); ok {
			name += fmt.Sprintf(" .id=%q", id)
		}
	}
	return name
}

// keepUndoneState leaves the state of a resource as it was when an update fails with safe_mode. The SDK would save the
// planned values, which the router has undone. It does so with sets even now, such as the ports of a firewall rule
// (normalizeNullValues): the read before the next plan corrects them.
func keepUndoneState(resources map[string]*schema.Resource) {
	for _, r := range resources {
		update := r.UpdateContext
		if update == nil {
			continue
		}
		r.UpdateContext = func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
			diags := update(ctx, d, m)
			if diags.HasError() && usesSafeMode(m) {
				d.Partial(true)
			}
			return diags
		}
	}
}

// wrappedClient is a client around another one.
type wrappedClient interface{ under() Client }

func usesSafeMode(m interface{}) bool {
	for {
		w, ok := m.(wrappedClient)
		if !ok {
			break
		}
		m = w.under()
	}
	_, ok := m.(*safeModeClient)
	return ok
}
