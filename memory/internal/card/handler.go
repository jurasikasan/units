package card

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	httpHelper "github.com/jurasikasan/units/shared/http"
)

// Handler serves cards over HTTP.
type Handler struct{ service *Service }

// NewHandler wraps a service.
func NewHandler(s *Service) *Handler { return &Handler{service: s} }

// RegisterRoutes mounts the card routes.
func RegisterRoutes(r *mux.Router, h *Handler) {
	r.HandleFunc("/owners/{owner}/cards", h.Create).Methods(http.MethodPost)
	r.HandleFunc("/owners/{owner}/cards", h.List).Methods(http.MethodGet)
	r.HandleFunc("/owners/{owner}/cards/{id}", h.Get).Methods(http.MethodGet)
	r.HandleFunc("/owners/{owner}/cards/{id}", h.Delete).Methods(http.MethodDelete)
	r.HandleFunc("/owners/{owner}/cards/{id}/marks", h.Lead).Methods(http.MethodPost)
	r.HandleFunc("/owners/{owner}/cards/{id}/versions", h.Add).Methods(http.MethodPost)
	r.HandleFunc("/owners/{owner}/cards/{id}/versions", h.Versions).Methods(http.MethodGet)
}

const maxBody = 1 << 20

// decode reads a JSON body, refusing fields the type does not have: a
// misspelt one would otherwise be dropped and the card kept without it.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		http.Error(w, "invalid request body: "+err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(mux.Vars(r)[name])
	if err != nil {
		http.Error(w, name+" is not a uuid", http.StatusBadRequest)
		return uuid.Nil, false
	}
	return id, true
}

func ids(w http.ResponseWriter, r *http.Request) (owner, id uuid.UUID, ok bool) {
	if owner, ok = pathID(w, r, "owner"); !ok {
		return
	}
	id, ok = pathID(w, r, "id")
	return
}

// answer writes what came of an act, its error as a status.
func answer(w http.ResponseWriter, status int, v any, err error) {
	switch {
	case err == nil:
		httpHelper.RespondWithJSON(w, status, v)
	case errors.Is(err, ErrNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, ErrInvalid):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, ErrTaken), errors.Is(err, ErrStale):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		log.Printf("card: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

// Create godoc
// @Summary      Begin a card
// @Description  Its object was met: 1 to 32 marks it is known by, a name when it has one. Nothing is known of it until a version is written.
// @Tags         cards
// @Accept       json
// @Produce      json
// @Param        owner path string       true "the subject whose memory it is"
// @Param        card  body card.NewCard true "name, marks"
// @Success      201  {object}  card.Card
// @Failure      400  {string}  string "Not as the contract has it"
// @Failure      409  {string}  string "A mark leads to another card of this owner"
// @Router       /owners/{owner}/cards [post]
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	owner, ok := pathID(w, r, "owner")
	if !ok {
		return
	}
	var n NewCard
	if !decode(w, r, &n) {
		return
	}
	c, err := h.service.Create(r.Context(), owner, n)
	answer(w, http.StatusCreated, c, err)
}

// List godoc
// @Summary      What an owner knows, or what the marks bring up
// @Description  Each card with its last version, the last thought over first, 1000 at most. With mark (repeated, up to 32): only the cards those marks lead to, each once.
// @Tags         cards
// @Produce      json
// @Param        owner path  string   true  "the subject whose memory it is"
// @Param        mark  query []string false "sense:value, e.g. hearing:urn:body:tikhon" collectionFormat(multi)
// @Success      200  {array}   card.Card
// @Failure      400  {string}  string "A mark that is not sense:value"
// @Router       /owners/{owner}/cards [get]
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	owner, ok := pathID(w, r, "owner")
	if !ok {
		return
	}
	var by []Mark
	for _, q := range r.URL.Query()["mark"] {
		s, v, _ := strings.Cut(q, ":")
		by = append(by, Mark{Sense: s, Value: v})
	}
	cs, err := h.service.List(r.Context(), owner, by)
	answer(w, http.StatusOK, cs, err)
}

// Get godoc
// @Summary      Read a card
// @Tags         cards
// @Produce      json
// @Param        owner path string true "the subject whose memory it is"
// @Param        id    path string true "card id"
// @Success      200  {object}  card.Card
// @Failure      404  {string}  string "This owner has no such card"
// @Router       /owners/{owner}/cards/{id} [get]
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	owner, id, ok := ids(w, r)
	if !ok {
		return
	}
	c, err := h.service.Get(r.Context(), owner, id)
	answer(w, http.StatusOK, c, err)
}

// Delete godoc
// @Summary      Forget a card
// @Description  The card, its marks and every version, for good.
// @Tags         cards
// @Param        owner path string true "the subject whose memory it is"
// @Param        id    path string true "card id"
// @Success      204
// @Failure      404  {string}  string "This owner has no such card"
// @Router       /owners/{owner}/cards/{id} [delete]
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	owner, id, ok := ids(w, r)
	if !ok {
		return
	}
	if err := h.service.Delete(r.Context(), owner, id); err != nil {
		answer(w, 0, nil, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Lead godoc
// @Summary      Have marks lead to a card
// @Description  A voice turned out to be somebody known: marks it had stay, these are added, taken from whichever card of this owner they led to.
// @Tags         cards
// @Accept       json
// @Produce      json
// @Param        owner path string     true "the subject whose memory it is"
// @Param        id    path string     true "card id"
// @Param        marks body card.Marks true "1 to 32 marks"
// @Success      200  {object}  card.Card
// @Failure      400  {string}  string "Not as the contract has it"
// @Failure      404  {string}  string "This owner has no such card"
// @Router       /owners/{owner}/cards/{id}/marks [post]
func (h *Handler) Lead(w http.ResponseWriter, r *http.Request) {
	owner, id, ok := ids(w, r)
	if !ok {
		return
	}
	var m Marks
	if !decode(w, r, &m) {
		return
	}
	c, err := h.service.Lead(r.Context(), owner, id, m.Marks)
	answer(w, http.StatusOK, c, err)
}

// Add godoc
// @Summary      Think a card over
// @Description  What is known from now on, whole; the versions before it stay. after: the number of the version it was made from, 0 for the first.
// @Tags         versions
// @Accept       json
// @Produce      json
// @Param        owner   path string          true "the subject whose memory it is"
// @Param        id      path string          true "card id"
// @Param        version body card.NewVersion true "after, lines, feeling, made_of"
// @Success      201  {object}  card.Version
// @Failure      400  {string}  string "Not as the contract has it"
// @Failure      404  {string}  string "This owner has no such card"
// @Failure      409  {string}  string "It was thought over since that version"
// @Router       /owners/{owner}/cards/{id}/versions [post]
func (h *Handler) Add(w http.ResponseWriter, r *http.Request) {
	owner, id, ok := ids(w, r)
	if !ok {
		return
	}
	var n NewVersion
	if !decode(w, r, &n) {
		return
	}
	v, err := h.service.Add(r.Context(), owner, id, n)
	answer(w, http.StatusCreated, v, err)
}

// Versions godoc
// @Summary      What was known before
// @Description  Every version, oldest first.
// @Tags         versions
// @Produce      json
// @Param        owner path string true "the subject whose memory it is"
// @Param        id    path string true "card id"
// @Success      200  {array}   card.Version
// @Failure      404  {string}  string "This owner has no such card"
// @Router       /owners/{owner}/cards/{id}/versions [get]
func (h *Handler) Versions(w http.ResponseWriter, r *http.Request) {
	owner, id, ok := ids(w, r)
	if !ok {
		return
	}
	vs, err := h.service.Versions(r.Context(), owner, id)
	answer(w, http.StatusOK, vs, err)
}
