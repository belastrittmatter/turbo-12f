package access

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// An avatar (a person's) and an icon (a team's) are one short descriptor: "" for the initials the app draws,
// "preset:<name>" for one of the generated pictures the app draws, or "blob:<sha256>" for an uploaded picture kept
// once in the blob store.

// AvatarPresets are the generated pictures to choose from. The app draws them from the name, so a new one needs
// only a name here and a drawing in the web app (web/src/lib/avatar.ts).
var AvatarPresets = []string{
	"orchid-kerb", "chequer", "pit-lane", "apex", "slipstream", "paddock",
	"lights-out", "podium", "grid", "sector", "lap", "turbo",
}

var blobAvatarRe = regexp.MustCompile(`^blob:[0-9a-f]{64}$`)

// MaxTeamNameRunes bounds a team's name: it is shown in the switcher and the sidebar.
const MaxTeamNameRunes = 60

// ValidAvatar reports whether d is a descriptor this factory draws or serves.
func ValidAvatar(d string) bool {
	if d == "" || blobAvatarRe.MatchString(d) {
		return true
	}
	if name, ok := strings.CutPrefix(d, "preset:"); ok {
		for _, p := range AvatarPresets {
			if p == name {
				return true
			}
		}
	}
	return false
}

// SetAvatar changes the signed-in account's avatar. An uploaded picture is stored by the caller first.
func (s Store) SetAvatar(by User, descriptor string) error {
	descriptor = strings.TrimSpace(descriptor)
	if !ValidAvatar(descriptor) {
		return inputError("choose one of the generated avatars or upload a picture")
	}
	email := Normalize(by.Email)
	return s.update(func(st *State) ([]map[string]any, error) {
		i, ok := st.user(email)
		if !ok {
			return nil, ErrDenied
		}
		if st.Users[i].Avatar == descriptor {
			return nil, nil
		}
		st.Users[i].Avatar = descriptor
		return []map[string]any{{"by": email, "action": "set-avatar", "avatar": kindOf(descriptor)}}, nil
	})
}

// SetTeamIcon changes a team's icon; team owners and Operators may.
func (s Store) SetTeamIcon(by User, teamSlug, descriptor string) error {
	teamSlug = strings.TrimSpace(teamSlug)
	descriptor = strings.TrimSpace(descriptor)
	if !ValidAvatar(descriptor) {
		return inputError("choose one of the generated icons or upload a picture")
	}
	return s.update(func(st *State) ([]map[string]any, error) {
		if !st.CanManageTeam(by, teamSlug) {
			return nil, ErrDenied
		}
		wt, ok := st.Workspaces[teamSlug]
		if !ok {
			return nil, inputError(fmt.Sprintf("team %q not found", teamSlug))
		}
		if wt.Icon == descriptor {
			return nil, nil
		}
		wt.Icon = descriptor
		st.Workspaces[teamSlug] = wt
		return []map[string]any{{"by": by.Email, "action": "set-team-icon", "team": teamSlug, "icon": kindOf(descriptor)}}, nil
	})
}

// UsesPicture reports whether an account or a team has descriptor ("blob:<sha256>") as its avatar or icon.
func (st State) UsesPicture(descriptor string) bool {
	if slices.ContainsFunc(st.Users, func(u User) bool { return u.Avatar == descriptor }) {
		return true
	}
	for _, wt := range st.Workspaces {
		if wt.Icon == descriptor {
			return true
		}
	}
	return false
}

func kindOf(d string) string {
	kind, _, _ := strings.Cut(d, ":")
	return kind
}

// ValidTeamName checks a team's name: something to read in a switcher, not a paragraph.
func ValidTeamName(name string) error {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return inputError("enter a team name")
	case utf8.RuneCountInString(name) > MaxTeamNameRunes:
		return inputError(fmt.Sprintf("keep the team name under %d characters", MaxTeamNameRunes))
	}
	return nil
}

// HandleSuggestion is the first free handle starting from want (already normalized and valid): want itself, then
// want-2, want-3 and so on.
func (st State) HandleSuggestion(want string) string {
	want = NormalizeHandle(want)
	if _, taken := st.HandleOwner(want); !taken {
		return want
	}
	for n := 2; n < 1000; n++ {
		suffix := fmt.Sprintf("-%d", n)
		cand := want[:min(len(want), 30-len(suffix))] + suffix
		if _, taken := st.HandleOwner(cand); !taken {
			return cand
		}
	}
	return want
}

// CheckHandle says whether handle can be claimed by email, and why not in a sentence. suggestion is a free handle near it.
func (st State) CheckHandle(email, handle string) (ok bool, reason, suggestion string) {
	handle = NormalizeHandle(handle)
	if handle == "" {
		return true, "", ""
	}
	if !handleRe.MatchString(handle) {
		return false, "A handle is 2-30 characters: lowercase letters, digits, hyphens or underscores, starting with a letter or digit.", ""
	}
	if reservedHandles[handle] {
		return false, fmt.Sprintf("@%s is reserved.", handle), ""
	}
	if owner, taken := st.HandleOwner(handle); taken && owner != Normalize(email) {
		return false, fmt.Sprintf("@%s is already taken.", handle), st.HandleSuggestion(handle)
	}
	return true, "", ""
}
