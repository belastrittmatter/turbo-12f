package access

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// A person's page in the factory (/u/<handle>) shows what they chose to say about themselves: a short bio and up to
// MaxPinned projects. It is kept apart from the Observer profile (profile.go), which is private to the person.

const (
	// MaxBioRunes keeps the bio to a line or two.
	MaxBioRunes = 160
	// MaxPinned is how many projects a person can pin to their page.
	MaxPinned = 6
)

// PublicProfile is what a person says about themselves on their page.
type PublicProfile struct {
	Bio    string   `json:"bio,omitempty"`
	Pinned []string `json:"pinned,omitempty"`
}

// ReadPublicProfile returns the account's bio and pinned projects; the zero value when it has none.
func (s Store) ReadPublicProfile(email string) (PublicProfile, error) {
	email = Normalize(email)
	if email == "" {
		return PublicProfile{}, nil
	}
	doc, err := s.DB.GetDoc(bg(), docPublicProfile, email)
	if errors.Is(err, db.ErrNotFound) {
		return PublicProfile{}, nil
	}
	if err != nil {
		return PublicProfile{}, err
	}
	var p PublicProfile
	return p, doc.Decode(&p)
}

// CleanPublicProfile trims the bio, drops blanks and repeats among the pinned projects and refuses what is too long.
func CleanPublicProfile(p PublicProfile) (PublicProfile, error) {
	p.Bio = strings.Join(strings.Fields(p.Bio), " ")
	if utf8.RuneCountInString(p.Bio) > MaxBioRunes {
		return PublicProfile{}, inputError(fmt.Sprintf("keep your bio under %d characters", MaxBioRunes))
	}
	seen := map[string]bool{}
	pinned := make([]string, 0, len(p.Pinned))
	for _, name := range p.Pinned {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		pinned = append(pinned, name)
	}
	if len(pinned) > MaxPinned {
		return PublicProfile{}, inputError(fmt.Sprintf("pin at most %d projects", MaxPinned))
	}
	p.Pinned = pinned
	if len(p.Pinned) == 0 {
		p.Pinned = nil
	}
	return p, nil
}

// SavePublicProfile replaces the account's bio and pinned projects with an already cleaned profile.
func (s Store) SavePublicProfile(email string, p PublicProfile) error {
	email = Normalize(email)
	if !validEmail(email) {
		return fmt.Errorf("%q is %w", email, ErrBadEmail)
	}
	_, err := s.DB.PutDoc(bg(), docPublicProfile, email, p, db.Any)
	return err
}
