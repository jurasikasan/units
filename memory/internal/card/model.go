// Package card is what a subject knows by experience: cards, the marks they
// are found by, and their versions.
package card

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	// ErrNotFound: its owner has no such card. Another's card is not found too.
	ErrNotFound = errors.New("card not found")
	// ErrInvalid: what was sent does not hold to the contract.
	ErrInvalid = errors.New("invalid")
	// ErrTaken: a mark of a new card leads to another one already.
	ErrTaken = errors.New("a mark leads to another card")
	// ErrStale: the card was thought over since the version this was made from.
	ErrStale = errors.New("the card has a newer version")
)

// Mark is what one sense tells the card's object by.
type Mark struct {
	Sense string `json:"sense" example:"hearing"`
	Value string `json:"value" example:"urn:body:tikhon:"` // opaque here
} // @name Mark

// MarkSpan is a mark a card has or had: until is when it was moved or taken
// off, absent while it leads here.
type MarkSpan struct {
	Mark
	Since time.Time  `json:"since"`
	Until *time.Time `json:"until,omitempty"`
} // @name MarkSpan

// What a line says of the card's object.
const (
	What     = "what"      // who or what it is
	Lived    = "lived"     // what I have been through with it
	TowardMe = "toward_me" // how it seems to take me
	Expect   = "expect"    // what I expect of it, or mean to do
)

// How its owner came by a line.
const (
	Seen    = "seen"    // perceived it, or did it
	Told    = "told"    // somebody said so
	Guessed = "guessed" // concluded it
)

// Line is one thing known.
type Line struct {
	Says   string `json:"says" enums:"what,lived,toward_me,expect"`
	Text   string `json:"text"`
	By     string `json:"by" enums:"seen,told,guessed"`
	Teller string `json:"teller,omitempty"` // who told, with by=told
	// RestsOn is the places of a journal the line comes from.
	RestsOn []Source `json:"rests_on,omitempty"`
} // @name Line

// Source is a stretch of a journal a version or a line was made of.
type Source struct {
	Journal string `json:"journal" example:"urn:threads:thread:37020655-0ded-4261-b775-29a035c3b534"`
	From    int64  `json:"from"`
	To      int64  `json:"to"`
} // @name Source

// Version is what is known, as it was once thought over.
type Version struct {
	Number int       `json:"number"`
	At     time.Time `json:"at"`
	Name   string    `json:"name"` // what its owner calls it, "" while it has no name for it
	Lines  []Line    `json:"lines"`
	// Feeling is how pleasant its object is, -1 to 1; absent: not felt.
	Feeling *float64 `json:"feeling,omitempty"`
	MadeOf  []Source `json:"made_of"`
} // @name Version

// NewVersion is a card thought over. After is the number of the version it
// was made from, 0 for the first.
type NewVersion struct {
	After   int      `json:"after"`
	Name    string   `json:"name,omitempty"`
	Lines   []Line   `json:"lines,omitempty"`
	Feeling *float64 `json:"feeling,omitempty"`
	MadeOf  []Source `json:"made_of,omitempty"`
} // @name NewVersion

// Card is something its owner knows, with what is known now.
type Card struct {
	ID        uuid.UUID `json:"id"`
	Owner     uuid.UUID `json:"owner"`
	Marks     []Mark    `json:"marks"`
	CreatedAt time.Time `json:"created_at"`
	Now       *Version  `json:"now,omitempty"` // the last version; absent before the first
} // @name Card

// NewCard is a card begun: its object met, nothing known of it yet.
type NewCard struct {
	Marks []Mark `json:"marks"`
} // @name NewCard

// Marks is marks to lead to a card from now on, or no more.
type Marks struct {
	Marks []Mark `json:"marks"`
} // @name Marks
