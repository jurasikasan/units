package space

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
)

// MaxLocation is the largest location a PUT takes: a few pictures in it.
const MaxLocation = 8 << 20

// Server is space's HTTP face.
type Server struct {
	Store Store
	World *World
}

// Handler routes the contract's calls.
func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /health", s.health)
	m.HandleFunc("GET /locations", s.locations)
	m.HandleFunc("GET /locations/{name}", s.location)
	m.HandleFunc("PUT /locations/{name}", s.putLocation)
	m.HandleFunc("DELETE /locations/{name}", s.deleteLocation)
	m.HandleFunc("GET /occupants", s.occupants)
	m.HandleFunc("GET /occupants/{body}", s.occupant)
	m.HandleFunc("PUT /occupants/{body}", s.putOccupant)
	m.HandleFunc("DELETE /occupants/{body}", s.deleteOccupant)
	m.HandleFunc("POST /occupants/{body}/go", s.goThrough)
	m.HandleFunc("GET /occupants/{body}/held", s.holding)
	m.HandleFunc("GET /absent", s.absents)
	m.HandleFunc("GET /absent/{body}", s.absent)
	m.HandleFunc("DELETE /absent/{body}", s.forget)
	m.HandleFunc("GET /things", s.things)
	m.HandleFunc("GET /things/{id}", s.thing)
	m.HandleFunc("PUT /things/{id}", s.putThing)
	m.HandleFunc("DELETE /things/{id}", s.deleteThing)
	m.HandleFunc("POST /things/{id}/take", s.moveThing("take"))
	m.HandleFunc("POST /things/{id}/drop", s.moveThing("drop"))
	m.HandleFunc("POST /things/{id}/give", s.moveThing("give"))
	return m
}

// view is a location with who is there, by body name.
type view struct {
	Location
	Occupants []string `json:"occupants"`
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	h := s.World.Health()
	if !s.World.read.Load() {
		h["status"] = "starting" // who is where is not read yet
		writeJSON(w, http.StatusServiceUnavailable, h)
		return
	}
	h["status"] = "ok"
	if occ, err := s.Store.Occupants(r.Context()); err == nil {
		h["occupants"] = len(occ)
	}
	writeJSON(w, http.StatusOK, h)
}

func (s *Server) who(r *http.Request) (map[string][]string, error) {
	occ, err := s.Store.Occupants(r.Context())
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, o := range occ {
		out[o.Location] = append(out[o.Location], o.Name)
	}
	return out, nil
}

func (s *Server) locations(w http.ResponseWriter, r *http.Request) {
	ls, err := s.Store.Locations(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	who, err := s.who(r)
	if err != nil {
		fail(w, err)
		return
	}
	out := make([]view, 0, len(ls))
	for _, l := range ls {
		out = append(out, view{l, nonNil(who[l.Name])})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) location(w http.ResponseWriter, r *http.Request) {
	l, err := s.Store.Location(r.Context(), r.PathValue("name"))
	if err != nil {
		fail(w, err)
		return
	}
	who, err := s.who(r)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view{l, nonNil(who[l.Name])})
}

func (s *Server) putLocation(w http.ResponseWriter, r *http.Request) {
	var l Location
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxLocation)).Decode(&l); err != nil {
		writeErr(w, http.StatusBadRequest, "a JSON body: title, timezone, sources, exits")
		return
	}
	l.Name = r.PathValue("name")
	l, err := l.Check()
	if err != nil {
		fail(w, err)
		return
	}
	// If-None-Match: * makes it only if it is not there (RFC 9110 §13.1.2).
	created, err := s.Store.PutLocation(r.Context(), l, r.Header.Get("If-None-Match") == "*")
	if err != nil {
		fail(w, err)
		return
	}
	code := http.StatusOK
	if created {
		code = http.StatusCreated
	}
	writeJSON(w, code, l)
}

func (s *Server) deleteLocation(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.Store.DeleteLocation(r.Context(), name); err != nil {
		fail(w, err)
		return
	}
	s.World.Log.Info("location taken away", "location", name)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) occupants(w http.ResponseWriter, r *http.Request) {
	occ, err := s.Store.Occupants(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	if occ == nil {
		occ = []Occupant{}
	}
	writeJSON(w, http.StatusOK, occ)
}

func (s *Server) occupant(w http.ResponseWriter, r *http.Request) {
	o, err := s.Store.Occupant(r.Context(), r.PathValue("body"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) putOccupant(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Location string `json:"location"`
		Body     string `json:"body"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "a JSON body: location, body")
		return
	}
	o, err := CheckOccupant(Occupant{Name: r.PathValue("body"), Location: in.Location, Body: in.Body})
	if err != nil {
		fail(w, err)
		return
	}
	now, prev, err := s.World.PutOccupant(r.Context(), o)
	if err != nil {
		fail(w, err)
		return
	}
	code := http.StatusOK
	if prev == nil {
		code = http.StatusCreated
	}
	writeJSON(w, code, now)
}

func (s *Server) deleteOccupant(w http.ResponseWriter, r *http.Request) {
	if err := s.World.DeleteOccupant(r.Context(), r.PathValue("body")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// holding is what a body in the world holds, asked by the body: with what it
// reaches a thing by.
func (s *Server) holding(w http.ResponseWriter, r *http.Request) {
	ts, err := Holding(r.Context(), s.Store, r.PathValue("body"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"things": ts})
}

func (s *Server) absents(w http.ResponseWriter, r *http.Request) {
	all, err := s.Store.Absents(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	if all == nil {
		all = []Absent{}
	}
	writeJSON(w, http.StatusOK, all)
}

func (s *Server) absent(w http.ResponseWriter, r *http.Request) {
	a, err := s.Store.Absent(r.Context(), r.PathValue("body"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) forget(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.Forget(r.Context(), r.PathValue("body")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// goThrough is an occupant going through an exit, its body asking: 200 with
// where it is now, 409 with why it did not go.
func (s *Server) goThrough(w http.ResponseWriter, r *http.Request) {
	var in struct{ From, Exit string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil || in.From == "" || in.Exit == "" {
		writeErr(w, http.StatusBadRequest, "a JSON body: from, exit")
		return
	}
	now, err := s.World.Go(r.Context(), r.PathValue("body"), in.From, in.Exit)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, now)
}

func (s *Server) things(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ts, err := s.Store.Things(r.Context(), ThingFilter{Location: q.Get("location"), HeldBy: q.Get("held_by")})
	if err != nil {
		fail(w, err)
		return
	}
	out := make([]Thing, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.told())
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) thing(w http.ResponseWriter, r *http.Request) {
	t, err := s.Store.Thing(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t.told())
}

func (s *Server) putThing(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Thing
		Headers map[string]string `json:"headers"` // absent: those kept
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "a JSON body: appearance, state, location or held_by, server, headers")
		return
	}
	t := in.Thing
	t.ID, t.Headers = r.PathValue("id"), in.Headers
	now, created, err := s.World.PutThing(r.Context(), t)
	if err != nil {
		fail(w, err)
		return
	}
	code := http.StatusOK
	if created {
		code = http.StatusCreated
	}
	writeJSON(w, code, now.told())
}

func (s *Server) deleteThing(w http.ResponseWriter, r *http.Request) {
	if err := s.World.DeleteThing(r.Context(), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// moveThing is a thing moved by one in the world, its body asking: 204, or 409
// with why not.
func (s *Server) moveThing(how string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct{ By, To string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil || in.By == "" || (how == "give") != (in.To != "") {
			writeErr(w, http.StatusBadRequest, "a JSON body: by, and of a give to")
			return
		}
		id, ctx := r.PathValue("id"), r.Context()
		var err error
		switch how {
		case "take":
			_, err = s.World.Take(ctx, id, in.By)
		case "drop":
			_, err = s.World.Drop(ctx, id, in.By)
		case "give":
			_, err = s.World.Give(ctx, id, in.By, in.To)
		}
		if err != nil {
			fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func fail(w http.ResponseWriter, err error) {
	var inUse InUse
	var refusal Refusal
	switch {
	case errors.As(err, &refusal):
		writeErr(w, http.StatusConflict, string(refusal))
	case errors.Is(err, ErrNotHere):
		writeErr(w, http.StatusNotFound, "not_found: "+err.Error())
	case errors.As(err, &inUse):
		writeErr(w, http.StatusConflict, "in_use: "+inUse.Error())
	case errors.Is(err, ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found: "+err.Error())
	case errors.Is(err, ErrExists):
		writeErr(w, http.StatusPreconditionFailed, "exists: "+err.Error())
	case errors.Is(err, ErrInvalid):
		writeErr(w, http.StatusBadRequest, "bad_request: "+err.Error())
	case errors.Is(err, ErrUnknownLocation):
		writeErr(w, http.StatusBadRequest, "unknown_location: "+err.Error())
	case errors.Is(err, ErrNoHolder):
		writeErr(w, http.StatusBadRequest, "unknown_holder: "+err.Error())
	default:
		slog.Warn("store failed", "err", err.Error())
		writeErr(w, http.StatusBadGateway, "store: something behind space failed")
	}
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
