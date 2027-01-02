package space

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jurasikasan/units/shared/events"
)

// The stream space tells moves on, and what it tells.
const (
	EventsStream = "space_events"
	EventsSource = "/space"
	TypeEntered  = "space.entered"
	TypeLeft     = "space.left"
)

// Publisher puts an event on space_events.
type Publisher interface {
	Publish(ctx context.Context, e events.Event) error
}

// Follower reads a body's stream from now on, for World.BodyEvent.
type Follower interface {
	Follow(ctx context.Context, body string) error
	Unfollow(body string)
}

// Counts are what space did since its start.
type Counts struct {
	Paired   atomic.Int64 // mouths paired with an ear
	Unpaired atomic.Int64
	Sent     atomic.Int64 // packs sent to an organ's ready bus
	Owed     atomic.Int64 // packs owed to an organ with no sense behind it, sent when one is
	Dropped  atomic.Int64 // packs a closed organ dropped
	Events   atomic.Int64 // body events acted on
	Refused  atomic.Int64 // acts refused
	Errors   atomic.Int64
}

// World is who is where, as space keeps it, and the bodies made to perceive
// by it. Every change goes through one lock: one thing happens at a time.
type World struct {
	Store  Store
	Pub    Publisher
	Follow Follower
	Client *http.Client
	Log    *slog.Logger
	// InWords: what is said is told to an ear in words beside its sound
	// (SPACE_SPEECH=words).
	InWords bool
	// SoundTapped: beside the words an ear is given the sound only while
	// somebody taps it for the sound (SPACE_SOUND=tapped).
	SoundTapped bool
	Counts      Counts
	mu          sync.Mutex
	here        map[string]*state
	read        atomic.Bool  // here is what the store has: nothing is done before
	errLast     atomic.Value // string
}

// state is one occupant: where, its body as last known (nil: not made, or
// let go), and the organs owed what is there (sent when a sense is behind).
type state struct {
	occ  Occupant
	self *Self
	owed map[string]bool
	// looks is what a body gone from its host looked like: those there saw it.
	looks json.RawMessage
}

// letGo is st's body gone from its host; it is in its location all the same.
func (st *state) letGo() {
	st.looks = st.seen()
	st.self = nil
}

// seen is what those in st's location saw of it last.
func (st *state) seen() json.RawMessage {
	if st.self != nil {
		return st.self.Looks()
	}
	return st.looks
}

// NewWorld is a world that reads who is in it at Reload, or before the first
// thing done in it.
func NewWorld(st Store, pub Publisher, f Follower, log *slog.Logger) *World {
	return &World{Store: st, Pub: pub, Follow: f, Log: log,
		Client: &http.Client{Timeout: 10 * time.Second}, here: map[string]*state{}}
}

var (
	errGone    = errors.New("the body is not on its host")
	errNoSense = errors.New("no sense behind the organ")
	errRefused = errors.New("refused") // an organ closed
)

// Reload is space's start: every occupant as kept, its stream followed from
// now, its body asked; every mouth paired anew, and what is there sent to
// every occupant's every perceiving organ, as a look_around of each.
func (w *World) Reload(ctx context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.reload(ctx)
}

// ready has who is in the world read before anything is done in it: a store that
// failed at the start leaves no world with nobody in it. Under w.mu.
func (w *World) ready(ctx context.Context) error {
	if w.read.Load() {
		return nil
	}
	return w.reload(context.WithoutCancel(ctx))
}

func (w *World) reload(ctx context.Context) error {
	occs, err := w.Store.Occupants(ctx)
	if err != nil {
		w.fail("occupants unread", err)
		return err
	}
	w.here = map[string]*state{}
	for _, o := range occs {
		st := &state{occ: o, owed: map[string]bool{}}
		w.here[o.Name] = st
		w.follow(ctx, o.Name)
		st.self, _ = w.self(ctx, st)
		if st.self != nil && st.self.Mouth != nil {
			// Every pair is made again, the same one too: a body does not tell
			// whom its mouth was paired as.
			for id := range st.self.Mouth.Targets {
				st.self.Mouth.Targets[id] = ""
			}
			st.self.Mouth.Words = nil
		}
	}
	w.read.Store(true)
	w.pairAll(ctx)
	for _, st := range w.sorted() {
		w.look(ctx, st, st.self.Perceiving())
	}
	w.Log.Info("reloaded", "occupants", len(occs))
	return nil
}

// turn waits for the one lock, for an act a body asks for. Who stopped waiting
// before it came has nothing done (the error); once begun an act is done whole,
// whoever asked still there or not.
func (w *World) turn(ctx context.Context) (context.Context, func(), error) {
	w.mu.Lock()
	if err := ctx.Err(); err != nil {
		w.mu.Unlock()
		return nil, nil, fmt.Errorf("not begun: %w", err)
	}
	if err := w.ready(ctx); err != nil {
		w.mu.Unlock()
		return nil, nil, err
	}
	return context.WithoutCancel(ctx), w.mu.Unlock, nil
}

// refused counts and logs an act that was refused.
func (w *World) refused(err error, about ...any) {
	var why Refusal
	if errors.As(err, &why) {
		w.Counts.Refused.Add(1)
		w.Log.Info("refused", append(about, "why", string(why))...)
	}
}

// PutOccupant is an occupant come in, or moved, by whoever runs the world
// (its PUT): prev is where it was. No location: where it is, or, come back into
// the world, where it was; so to ask that it be in the world never moves it. Kept and done under the one lock, so an
// act that moves it (go) comes before or after, never between. The same again
// waits for nobody and does nothing.
func (w *World) PutOccupant(ctx context.Context, o Occupant) (now Occupant, prev *Occupant, err error) {
	if is, err := w.Store.Occupant(ctx, o.Name); err == nil && w.read.Load() &&
		(o.Location == "" || is.Location == o.Location) && (o.Body == "" || is.Body == o.Body) {
		return is, &is, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.ready(ctx); err != nil {
		return Occupant{}, nil, err
	}
	now, prev, err = w.Store.PutOccupant(ctx, o)
	if err == nil && (prev == nil || prev.Location != now.Location || prev.Body != now.Body) {
		w.enter(ctx, now, prev, put)
	}
	return now, prev, err
}

// enter is an occupant come into a location, or moved there from prev, how it
// went as the others see it.
func (w *World) enter(ctx context.Context, now Occupant, prev *Occupant, how going) {
	if prev != nil && prev.Location != now.Location {
		w.publish(ctx, TypeLeft, *prev)
	}
	if prev == nil || prev.Location != now.Location {
		w.publish(ctx, TypeEntered, now)
	}
	st := &state{occ: now, owed: map[string]bool{}}
	was := w.here[now.Name]
	if was != nil {
		st.self = was.self
		if was.occ.Location == now.Location {
			st.looks = was.seen()
		}
	}
	w.here[now.Name] = st
	if was != nil && was.occ.Location != now.Location {
		w.showDone(ctx, was, how.left)
	}
	w.follow(ctx, now.Name) // before asking the body: a body.made after this is read
	if self, err := w.self(ctx, st); err == nil || errors.Is(err, errGone) {
		st.self = self
	}
	if how.afoot && st.self != nil {
		st.self.State = nil // its body says so once it has its answer
	}
	w.Log.Info("entered", "body", now.Name, "location", now.Location, "made", st.self != nil)
	w.pairAll(ctx)
	if was == nil || was.occ.Body != now.Body {
		w.handsChanged(ctx, st)
	}
	if how.came != "" {
		w.showDone(ctx, st, how.came)
	}
	w.arrive(ctx, st)
}

// DeleteOccupant is an occupant gone out of the world (its DELETE): its mouth
// unpaired, the others' mouths unpaired from its ear. Where it was is kept, and
// what it holds. ErrNotFound when it was not in it.
func (w *World) DeleteOccupant(ctx context.Context, name string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.ready(ctx); err != nil {
		return err
	}
	o, err := w.Store.DeleteOccupant(ctx, name)
	if err != nil {
		return err
	}
	w.publish(ctx, TypeLeft, o)
	st := w.here[o.Name]
	w.handsChanged(ctx, st) // in no world, it holds what nobody can say
	delete(w.here, o.Name)
	w.Follow.Unfollow(o.Name)
	if st != nil && st.self != nil && st.self.Mouth != nil {
		for _, t := range keys(st.self.Mouth.Targets) {
			w.unpair(ctx, st, t)
		}
	}
	w.Log.Info("left", "body", o.Name, "location", o.Location)
	w.pairAll(ctx)
	if st != nil {
		w.showDone(ctx, st, hasLeft)
	}
	return nil
}

// hasLeft is what those who stay see of one taken elsewhere or out of the
// world: space's own words, the same wherever it went.
const hasLeft = "has left"

// showDone shows the others in st's location what st did, from st itself and
// as an occurrence: to the organs that take its appearance. One not seen
// does it unseen.
func (w *World) showDone(ctx context.Context, st *state, what string) {
	w.show(ctx, st.occ.Location, st, func(_ *state, organ string) []Record {
		if len(Seen(organ, st.occ.Name, st.seen())) == 0 {
			return nil
		}
		recs := Seen(organ, st.occ.Name, Words(what))
		for i := range recs {
			recs[i].IsState = false
		}
		return recs
	})
}

// BodyEvent is one entry of an occupant's stream (body CONTRACT §2.2).
func (w *World) BodyEvent(ctx context.Context, body, typ string, data []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ready(ctx) != nil {
		return
	}
	st := w.here[body]
	if st == nil {
		return
	}
	switch typ {
	case "body.made":
		var d struct {
			Body Self `json:"body"`
		}
		if err := json.Unmarshal(data, &d); err != nil {
			w.fail("body.made unread", err, "body", body)
			return
		}
		w.Counts.Events.Add(1)
		st.self, st.owed = &d.Body, map[string]bool{}
		w.Log.Info("made", "body", body)
		w.pairAll(ctx)
		w.arrive(ctx, st)
	case "body.let-go":
		w.Counts.Events.Add(1)
		st.letGo()
		st.owed = map[string]bool{}
		w.Log.Info("let go", "body", body)
		w.pairAll(ctx)
	case "body.sense-attached", "body.sense-detached":
		var d struct {
			Organ string `json:"organ"`
		}
		if err := json.Unmarshal(data, &d); err != nil {
			w.fail(typ+" unread", err, "body", body)
			return
		}
		w.Counts.Events.Add(1)
		if !w.known(ctx, st) {
			return
		}
		o := st.self.organ(d.Organ)
		if o == nil {
			return
		}
		o.Sense = typ == "body.sense-attached"
		if !o.Sense {
			st.owed[d.Organ] = true // a new session behind it has taken nothing in
			return
		}
		if st.owed[d.Organ] {
			w.deliver(ctx, st, d.Organ)
		}
	case "body.woke":
		// Asleep it perceived nothing: what came and went meanwhile, and what
		// stands there still, it sees and hears on waking.
		w.Counts.Events.Add(1)
		if !w.known(ctx, st) {
			return
		}
		w.Log.Info("woke", "body", body)
		w.look(ctx, st, st.self.Perceiving())
	case "body.state-changed":
		w.stateChanged(ctx, st, data)
	case "body.organ-tapped", "body.organ-untapped":
		var d struct {
			Organ string `json:"organ"`
			ID    string `json:"tap"`
			Tap
		}
		if err := json.Unmarshal(data, &d); err != nil {
			w.fail(typ+" unread", err, "body", body)
			return
		}
		if d.Organ != "ear" || !w.SoundTapped || !w.known(ctx, st) {
			return
		}
		o := st.self.organ(d.Organ)
		if o == nil {
			return
		}
		w.Counts.Events.Add(1)
		if typ == "body.organ-untapped" {
			delete(o.Taps, d.ID)
		} else {
			if o.Taps == nil {
				o.Taps = map[string]Tap{}
			}
			o.Taps[d.ID] = d.Tap
		}
		w.pairAll(ctx)
	case "body.act-complete":
		var d struct {
			Thing   string          `json:"thing"` // a call through a held thing: not the body's own act
			Tool    string          `json:"tool"`
			Args    json.RawMessage `json:"args"`
			IsError bool            `json:"is_error"`
		}
		if err := json.Unmarshal(data, &d); err != nil || d.IsError || d.Thing != "" {
			return
		}
		if d.Tool != "look_around" {
			return
		}
		w.Counts.Events.Add(1)
		if !w.known(ctx, st) {
			return
		}
		var a struct {
			Organs []string `json:"organs"`
		}
		_ = json.Unmarshal(d.Args, &a)
		w.Log.Info("looks around", "body", body, "organs", a.Organs)
		w.look(ctx, st, a.Organs)
	}
}

// look sends what is there to these organs of st's.
func (w *World) look(ctx context.Context, st *state, organs []string) {
	for _, organ := range organs {
		st.owed[organ] = true
		w.deliver(ctx, st, organ)
	}
}

// Reconcile asks every occupant's body anew and fixes the pairings, in case
// an event was missed; a body found made that space had not seen made is
// owed its arrival, and what is owed to an organ with a sense behind it now
// is sent.
func (w *World) Reconcile(ctx context.Context) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ready(ctx) != nil {
		return
	}
	var arrived []*state
	for _, st := range w.sorted() {
		self, err := w.self(ctx, st)
		switch {
		case errors.Is(err, errGone):
			st.letGo()
		case err != nil:
		default:
			if st.self == nil {
				arrived = append(arrived, st)
			}
			st.self = self
		}
	}
	w.pairAll(ctx)
	for _, st := range arrived {
		w.arrive(ctx, st)
	}
	for _, st := range w.sorted() {
		for _, organ := range keysBool(st.owed) {
			w.deliver(ctx, st, organ)
		}
	}
}

// arrive is st come into its location (or made anew there): what is there
// owed to its every perceiving organ, and its appearance shown to the
// others there, with who is doing what there when it comes doing something.
func (w *World) arrive(ctx context.Context, st *state) {
	if st.self == nil {
		return // not made yet: its body.made brings it in
	}
	w.look(ctx, st, st.self.Perceiving())
	looks := st.self.Looks()
	var loc *Location
	if st.self.doing() != "" {
		l, err := w.Store.Location(ctx, st.occ.Location)
		if err != nil {
			w.fail("location unread", err, "location", st.occ.Location)
		} else {
			loc = &l
		}
	}
	w.show(ctx, st.occ.Location, st, func(o *state, organ string) []Record {
		recs := on(visitOf(o.occ.Entered, st.occ.Entered), Seen(organ, st.occ.Name, looks))
		if loc != nil && len(recs) > 0 {
			recs = append(recs, place(*loc, organ, o.occ.Name, o.occ.Entered, w.hereList())...)
		}
		return recs
	})
}

// show sends to every organ of those in a location (but except) what it
// takes of something come there: seen(viewer, organ), nothing when it takes
// nothing. One owed its organ's scene gets it in that scene instead; an
// organ with no sense behind it is owed nothing.
func (w *World) show(ctx context.Context, location string, except *state, seen func(viewer *state, organ string) []Record) {
	for _, o := range w.sorted() {
		if o == except || o.occ.Location != location {
			continue
		}
		for _, organ := range o.self.Perceiving() {
			if o.owed[organ] {
				continue
			}
			if org := o.self.organ(organ); org == nil || !org.Sense {
				continue
			}
			if recs := seen(o, organ); len(recs) > 0 {
				w.sendTo(ctx, o, organ, recs)
			}
		}
	}
}

// deliver sends what is there to one organ of st, or keeps it owed until a
// sense is behind the organ.
func (w *World) deliver(ctx context.Context, st *state, organ string) {
	o := st.self.organ(organ)
	if o == nil {
		delete(st.owed, organ)
		return
	}
	if !o.Sense {
		st.owed[organ] = true
		w.Counts.Owed.Add(1)
		return
	}
	loc, err := w.Store.Location(ctx, st.occ.Location)
	if err != nil {
		w.fail("location unread", err, "location", st.occ.Location)
		st.owed[organ] = true
		return
	}
	things, err := w.Store.Things(ctx, ThingFilter{Location: st.occ.Location})
	if err != nil {
		w.fail("things unread", err, "location", st.occ.Location)
		st.owed[organ] = true
		return
	}
	if w.sendTo(ctx, st, organ, Scene(loc, organ, st.occ.Name, w.hereList(), things)) {
		delete(st.owed, organ)
	} else {
		st.owed[organ] = true
	}
}

// sendTo posts a pack to an organ's ready bus: true when it is done with
// (taken, or dropped by a closed organ), false when it is still owed.
func (w *World) sendTo(ctx context.Context, st *state, organ string, pack []Record) bool {
	if len(pack) == 0 {
		return true
	}
	b, _ := json.Marshal(pack)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, st.occ.Body+"/"+organ+"/in", bytes.NewReader(b))
	if err != nil {
		w.fail("ready bus", err, "body", st.occ.Name)
		return false
	}
	req.Header.Set("Content-Type", "application/senml+json")
	err = w.do(req, nil)
	switch {
	case err == nil:
		w.Counts.Sent.Add(1)
		w.Log.Info("sent", "body", st.occ.Name, "organ", organ, "records", len(pack), "location", st.occ.Location)
		return true
	case errors.Is(err, errRefused):
		w.Counts.Dropped.Add(1)
		w.Log.Info("dropped: the organ is closed", "body", st.occ.Name, "organ", organ)
		return true
	case errors.Is(err, errNoSense):
		if o := st.self.organ(organ); o != nil {
			o.Sense = false
		}
		w.Counts.Owed.Add(1)
		return false
	default:
		w.fail("ready bus", err, "body", st.occ.Name, "organ", organ)
		return false
	}
}

// pairAll makes every mouth heard by every other ear in its location and by
// no other: undone first, then made. A mouth is paired as its body, under the
// name its appearance is seen by, so who is seen and heard is one source.
func (w *World) pairAll(ctx context.Context) {
	pair, unpair := Plan(w.hereList(), w.InWords, w.SoundTapped)
	for _, p := range unpair {
		w.unpair(ctx, w.here[p.Mouth], p.Target)
	}
	for _, p := range pair {
		st := w.here[p.Mouth]
		aim := map[string]string{"as": bodySender(p.Mouth)}
		if p.To != "" {
			aim["to"] = p.To
		}
		if p.In != "" {
			aim["in"] = p.In
		}
		err := w.call(ctx, http.MethodPut, st.occ.Body+"/mouth/targets/"+p.Target, aim, nil)
		if err != nil {
			w.fail("pair", err, "mouth", p.Mouth, "target", p.Target)
			continue
		}
		if st.self.Mouth.Targets == nil {
			st.self.Mouth.Targets = map[string]string{}
		}
		st.self.Mouth.Targets[p.Target] = p.To
		if p.In != "" && st.self.Mouth.Words == nil {
			st.self.Mouth.Words = map[string]string{}
		}
		if p.In != "" {
			st.self.Mouth.Words[p.Target] = p.In
		} else {
			delete(st.self.Mouth.Words, p.Target)
		}
		w.Counts.Paired.Add(1)
		w.Log.Info("paired", "mouth", p.Mouth, "target", p.Target, "to", p.To, "in", p.In)
	}
}

func (w *World) unpair(ctx context.Context, st *state, target string) {
	err := w.call(ctx, http.MethodDelete, st.occ.Body+"/mouth/targets/"+target, nil, nil)
	if err != nil && !errors.Is(err, errGone) {
		w.fail("unpair", err, "mouth", st.occ.Name, "target", target)
		return
	}
	delete(st.self.Mouth.Targets, target)
	delete(st.self.Mouth.Words, target)
	w.Counts.Unpaired.Add(1)
	w.Log.Info("unpaired", "mouth", st.occ.Name, "target", target)
}

// known makes sure st's body is known, asking it when it is not.
func (w *World) known(ctx context.Context, st *state) bool {
	if st.self == nil {
		st.self, _ = w.self(ctx, st)
	}
	return st.self != nil
}

// self asks the body's host for it (GET {body}): errGone when it is not made.
func (w *World) self(ctx context.Context, st *state) (*Self, error) {
	var s Self
	if err := w.call(ctx, http.MethodGet, st.occ.Body, nil, &s); err != nil {
		if !errors.Is(err, errGone) {
			w.fail("body unread", err, "body", st.occ.Name)
		}
		return nil, err
	}
	return &s, nil
}

func (w *World) follow(ctx context.Context, body string) {
	if err := w.Follow.Follow(ctx, body); err != nil {
		w.fail("stream not followed", err, "body", body)
	}
}

func (w *World) publish(ctx context.Context, typ string, o Occupant) {
	err := w.Pub.Publish(ctx, events.Event{Type: typ, Subject: o.Name,
		Data: map[string]any{"body": o.Name, "location": o.Location}})
	if err != nil {
		w.fail("not published", err, "type", typ)
	}
}

func (w *World) fail(what string, err error, kv ...any) {
	w.Counts.Errors.Add(1)
	w.errLast.Store(what + ": " + err.Error())
	w.Log.Warn(what, append(kv, "err", err.Error())...)
}

func (w *World) sorted() []*state {
	out := make([]*state, 0, len(w.here))
	for _, st := range w.here {
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].occ.Name < out[j].occ.Name })
	return out
}

func (w *World) hereList() []Here {
	out := make([]Here, 0, len(w.here))
	for _, st := range w.sorted() {
		out = append(out, Here{Name: st.occ.Name, Location: st.occ.Location, Self: st.self, Entered: st.occ.Entered})
	}
	return out
}

// Health is the counts, how many are here, and the last failure.
func (w *World) Health() map[string]any {
	c := &w.Counts
	h := map[string]any{"counts": map[string]int64{
		"paired": c.Paired.Load(), "unpaired": c.Unpaired.Load(), "sent": c.Sent.Load(), "owed": c.Owed.Load(),
		"dropped": c.Dropped.Load(), "events": c.Events.Load(), "errors": c.Errors.Load(),
		"refused": c.Refused.Load(),
	}}
	if e, _ := w.errLast.Load().(string); e != "" {
		h["last_error"] = e
	}
	return h
}

func (w *World) call(ctx context.Context, method, url string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return w.do(req, out)
}

func (w *World) do(req *http.Request, out any) error {
	resp, err := w.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return errGone
	case http.StatusConflict:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("%w: %s", errRefused, strings.TrimSpace(string(b)))
	case http.StatusServiceUnavailable:
		return errNoSense
	}
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("%s %s: %d %s", req.Method, req.URL, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func keysBool(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
