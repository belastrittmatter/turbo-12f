package access

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var AvatarPresets = []string{
	"orchid-kerb", "chequer", "pit-lane", "apex", "slipstream", "paddock",
	"lights-out", "podium", "grid", "sector", "lap", "turbo",
}

var blobAvatarRe = regexp.MustCompile(`^blob:[0-9a-f]{64}$`)

const MaxTeamNameRunes = 60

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
