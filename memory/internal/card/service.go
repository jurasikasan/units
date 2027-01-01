package card

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// The most a card takes. What is kept in mind is short: it goes to a mind
// whole, beside what it perceives.
const (
	MaxMarks   = 32 // in one request
	MaxValue   = 512
	MaxName    = 200
	MaxLines   = 16
	MaxText    = 500 // characters in a line
	MaxSources = 64
	MaxCards   = 1000 // in one answer
)

var sense = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// Repository keeps cards. Every act is one owner's: another's card is not found.
type Repository interface {
	Create(ctx context.Context, owner uuid.UUID, n NewCard) (Card, error)
	List(ctx context.Context, owner uuid.UUID, by []Mark, limit int) ([]Card, error)
	Get(ctx context.Context, owner, id uuid.UUID) (Card, error)
	Delete(ctx context.Context, owner, id uuid.UUID) error
	Lead(ctx context.Context, owner, id uuid.UUID, marks []Mark) error
	Unmark(ctx context.Context, owner, id uuid.UUID, marks []Mark) error
	Marks(ctx context.Context, owner, id uuid.UUID) ([]MarkSpan, error)
	Add(ctx context.Context, owner, id uuid.UUID, v NewVersion) (Version, error)
	Versions(ctx context.Context, owner, id uuid.UUID) ([]Version, error)
}

// Service holds what comes in to the contract.
type Service struct{ repo Repository }

// NewService wraps a repository.
func NewService(r Repository) *Service { return &Service{repo: r} }

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
}

// words holds a string to what the store can keep: UTF-8 with no NUL in it.
func words(what string, ss ...string) error {
	for _, s := range ss {
		if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
			return invalid("%s is UTF-8 with no NUL in it", what)
		}
	}
	return nil
}

func checkMarks(marks []Mark) error {
	if len(marks) == 0 || len(marks) > MaxMarks {
		return invalid("1 to %d marks", MaxMarks)
	}
	seen := map[Mark]bool{}
	for _, m := range marks {
		if !sense.MatchString(m.Sense) {
			return invalid("a mark's sense is a word of a-z, 0-9, _ and -")
		}
		if strings.TrimSpace(m.Value) == "" || len(m.Value) > MaxValue {
			return invalid("a mark's value is 1 to %d bytes", MaxValue)
		}
		if err := words("a mark's value", m.Value); err != nil {
			return err
		}
		if seen[m] {
			return invalid("the mark %s:%s is given twice", m.Sense, m.Value)
		}
		seen[m] = true
	}
	return nil
}

func checkVersion(v NewVersion) error {
	if v.After < 0 {
		return invalid("after is a version's number, or 0")
	}
	if len(v.Lines) == 0 && v.Feeling == nil && v.Name == "" {
		return invalid("a version has a name, lines or a feeling")
	}
	if utf8.RuneCountInString(v.Name) > MaxName {
		return invalid("a name is at most %d characters", MaxName)
	}
	if err := words("a name", v.Name); err != nil {
		return err
	}
	if len(v.Lines) > MaxLines {
		return invalid("at most %d lines", MaxLines)
	}
	for i, l := range v.Lines {
		switch l.Says {
		case What, Lived, TowardMe, Expect:
		default:
			return invalid("line %d: says is what, lived, toward_me or expect", i+1)
		}
		switch l.By {
		case Seen, Told, Guessed:
		default:
			return invalid("line %d: by is seen, told or guessed", i+1)
		}
		if l.Teller != "" && l.By != Told {
			return invalid("line %d: only what was told has a teller", i+1)
		}
		if n := utf8.RuneCountInString(l.Text); strings.TrimSpace(l.Text) == "" || n > MaxText {
			return invalid("line %d: text is 1 to %d characters", i+1, MaxText)
		}
		if len(l.Teller) > MaxValue {
			return invalid("line %d: a teller is at most %d bytes", i+1, MaxValue)
		}
		if err := words(fmt.Sprintf("line %d", i+1), l.Text, l.Teller); err != nil {
			return err
		}
		if err := checkSources(fmt.Sprintf("line %d: rests_on", i+1), l.RestsOn); err != nil {
			return err
		}
	}
	if f := v.Feeling; f != nil && !(*f >= -1 && *f <= 1) {
		return invalid("a feeling is -1 to 1")
	}
	return checkSources("made_of", v.MadeOf)
}

func checkSources(field string, from []Source) error {
	if len(from) > MaxSources {
		return invalid("%s has at most %d stretches", field, MaxSources)
	}
	for _, s := range from {
		if s.Journal == "" || len(s.Journal) > MaxValue || s.From < 1 || s.To < s.From {
			return invalid("%s names a journal, from 1 on, to not before from", field)
		}
		if err := words(field, s.Journal); err != nil {
			return err
		}
	}
	return nil
}

// Create begins a card.
func (s *Service) Create(ctx context.Context, owner uuid.UUID, n NewCard) (Card, error) {
	if err := checkMarks(n.Marks); err != nil {
		return Card{}, err
	}
	return s.repo.Create(ctx, owner, n)
}

// List is an owner's cards: those the marks lead to, all when by is empty.
func (s *Service) List(ctx context.Context, owner uuid.UUID, by []Mark) ([]Card, error) {
	if len(by) > 0 {
		if err := checkMarks(by); err != nil {
			return nil, err
		}
	}
	return s.repo.List(ctx, owner, by, MaxCards)
}

// Get is one card.
func (s *Service) Get(ctx context.Context, owner, id uuid.UUID) (Card, error) {
	return s.repo.Get(ctx, owner, id)
}

// Delete forgets a card for good.
func (s *Service) Delete(ctx context.Context, owner, id uuid.UUID) error {
	return s.repo.Delete(ctx, owner, id)
}

// Lead has marks lead to a card, whichever one of its owner's they led to.
func (s *Service) Lead(ctx context.Context, owner, id uuid.UUID, marks []Mark) (Card, error) {
	if err := checkMarks(marks); err != nil {
		return Card{}, err
	}
	if err := s.repo.Lead(ctx, owner, id, marks); err != nil {
		return Card{}, err
	}
	return s.repo.Get(ctx, owner, id)
}

// Unmark has marks lead to a card no more; one that does not is no error.
func (s *Service) Unmark(ctx context.Context, owner, id uuid.UUID, marks []Mark) (Card, error) {
	if err := checkMarks(marks); err != nil {
		return Card{}, err
	}
	if err := s.repo.Unmark(ctx, owner, id, marks); err != nil {
		return Card{}, err
	}
	return s.repo.Get(ctx, owner, id)
}

// Marks is every mark a card has or had, in the order they came to it.
func (s *Service) Marks(ctx context.Context, owner, id uuid.UUID) ([]MarkSpan, error) {
	return s.repo.Marks(ctx, owner, id)
}

// Add writes what is known anew; the versions before it stay.
func (s *Service) Add(ctx context.Context, owner, id uuid.UUID, v NewVersion) (Version, error) {
	if err := checkVersion(v); err != nil {
		return Version{}, err
	}
	return s.repo.Add(ctx, owner, id, v)
}

// Versions is all that was known, oldest first.
func (s *Service) Versions(ctx context.Context, owner, id uuid.UUID) ([]Version, error) {
	return s.repo.Versions(ctx, owner, id)
}
