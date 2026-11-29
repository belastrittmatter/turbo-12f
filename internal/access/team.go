package access

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type InviteOptions struct {
	Password  string
	Tailscale string
	// AllowCreate lets a non-Operator team owner create an account for a new address; the caller must only set it when
	// the invite link reaches the invitee by mail and never the inviter.
	AllowCreate bool
}

type ProductMember struct {
	Email string
	Level string
}

func (st State) IsOperator(email string) bool {
	i, ok := st.user(email)
	return ok && st.Users[i].Operator
}

func (st State) CanManageProduct(u User, product string) bool {
	if st.IsOperator(u.Email) {
		return true
	}
	if product == "" {
		return false
	}
	lvl, ok := st.Level(u, product)
	return ok && lvl == Editor
}

func (st State) Operators() []string {
	ops := make([]string, 0)
	for _, u := range st.Users {
		if u.Operator {
			ops = append(ops, u.Email)
		}
	}
	slices.Sort(ops)
	return ops
}

func (st State) ProductMembers(product string) []ProductMember {
	team := st.Teams[product]
	members := make([]ProductMember, 0, len(team))
	for email, lvl := range team {
		if st.IsOperator(email) {
			continue
		}
		members = append(members, ProductMember{Email: email, Level: lvl})
	}
	slices.SortFunc(members, func(a, b ProductMember) int { return strings.Compare(a.Email, b.Email) })
	return members
}

func (s Store) canManageProduct(st *State, by User, product string) bool {
	return st.CanManageProduct(by, product)
}

func (s Store) validateInviteInputs(product, email, level, password, tailscale string) (string, string, string, string, error) {
	product = strings.TrimSpace(product)
	email = Normalize(email)
	level = strings.TrimSpace(level)
	tailscale = Normalize(tailscale)
	switch {
	case !validEmail(email):
		return "", "", "", "", fmt.Errorf("%q is %w", email, ErrBadEmail)
	case level != Viewer && level != Editor:
		return "", "", "", "", inputError(fmt.Sprintf("level %q is not viewer or editor", level))
	case product == "":
		return "", "", "", "", inputError("name the product")
	case tailscale != "" && !validTailscaleLogin(tailscale):
		return "", "", "", "", fmt.Errorf("%q is %w", tailscale, ErrBadTailscale)
	}
	if password != "" {
		if err := ValidatePassword(password); err != nil {
			return "", "", "", "", err
		}
	}
	return product, email, level, tailscale, nil
}

func (s Store) applyProductMemberLocked(st *State, by User, product, email, level, pwHash, tailscale string, mintLink bool) (link, prevLevel string, entry map[string]any, err error) {
	if i, ok := st.user(email); !ok {
		if err = st.addUser(User{Email: email, Created: unix(s.now()), PasswordHash: pwHash}); err != nil {
			return "", "", nil, err
		}
	} else {
		if pwHash != "" && st.Users[i].PasswordHash != "" {
			return "", "", nil, inputError(fmt.Sprintf("%s already has a password; use Reset password to change it", email))
		}
		if tailscale != "" && st.Users[i].Tailscale != "" && st.Users[i].Tailscale != tailscale {
			return "", "", nil, inputError(fmt.Sprintf("%s already has a Tailscale login; use Edit Tailscale to change it", email))
		}
		if pwHash != "" {
			st.Users[i].PasswordHash = pwHash
		}
	}
	if tailscale != "" {
		if err = setTailscale(st, email, tailscale); err != nil {
			return "", "", nil, err
		}
	}
	if mintLink {
		delete(st.Asking, email)
	}
	if st.Teams[product] == nil {
		st.Teams[product] = map[string]string{}
	}
	prevLevel = st.Teams[product][email]
	st.Teams[product][email] = level
	if mintLink {
		link, err = s.link(st, email, PurposeInvite)
	}
	entry = map[string]any{"by": by.Email, "action": "invite", "email": email, "product": product, "level": level}
	if tailscale != "" {
		entry["tailscale"] = tailscale
	}
	return link, prevLevel, entry, err
}

func (s Store) Invite(by User, product, email, level string, opts InviteOptions) (string, error) {
	if !by.Operator {
		return "", ErrDenied
	}
	var err error
	var tailscale string
	product, email, level, tailscale, err = s.validateInviteInputs(product, email, level, opts.Password, opts.Tailscale)
	if err != nil {
		return "", err
	}
	st, err := s.Read()
	if err != nil {
		return "", err
	}
	if !s.stillOperator(&st, by) {
		return "", ErrDenied
	}
	var pwHash string
	if opts.Password != "" {
		if pwHash, err = HashPassword(opts.Password); err != nil {
			return "", err
		}
	}
	var link string
	err = s.update(func(st *State) ([]map[string]any, error) {
		if !by.Operator || !s.stillOperator(st, by) {
			return nil, ErrDenied
		}
		var entry map[string]any
		link, _, entry, err = s.applyProductMemberLocked(st, by, product, email, level, pwHash, tailscale, true)
		return []map[string]any{entry}, err
	})
	return link, err
}

func (s Store) ShareProduct(by User, product, email, level string) (link string, prevLevel string, err error) {
	return s.ShareProductWithOptions(by, product, email, level, InviteOptions{})
}

func (s Store) ShareProductWithOptions(by User, product, email, level string, opts InviteOptions) (link string, prevLevel string, err error) {
	var tailscale string
	product, email, level, tailscale, err = s.validateInviteInputs(product, email, level, opts.Password, opts.Tailscale)
	if err != nil {
		return "", "", err
	}
	var pwHash string
	if opts.Password != "" {
		if pwHash, err = HashPassword(opts.Password); err != nil {
			return "", "", err
		}
	}
	err = s.update(func(st *State) ([]map[string]any, error) {
		if !s.canManageProduct(st, by, product) {
			return nil, ErrDenied
		}
		isOp := st.IsOperator(by.Email)
		if (pwHash != "" || tailscale != "") && !isOp {
			return nil, ErrDenied
		}
		idx, exists := st.user(email)
		if exists && st.Users[idx].Operator {
			return nil, inputError(fmt.Sprintf("%s is already an Operator with access to every product", email))
		}
		if !exists && !isOp {
			if _, asking := st.Asking[email]; asking {
				return nil, inputError(fmt.Sprintf("%s has a pending sign-up awaiting Operator approval", email))
			}
			return nil, fmt.Errorf("only an Operator can create an account for %s: %w", email, ErrDenied)
		}
		var entry map[string]any
		link, prevLevel, entry, err = s.applyProductMemberLocked(st, by, product, email, level, pwHash, tailscale, !exists)
		if err != nil {
			return nil, err
		}
		if prevLevel != "" {
			entry["previous_level"] = prevLevel
		}
		return []map[string]any{entry}, nil
	})
	return link, prevLevel, err
}

func (s Store) RemoveProductTeam(by User, product string) error {
	product = strings.TrimSpace(product)
	if product == "" {
		return nil
	}
	return s.update(func(st *State) ([]map[string]any, error) {
		if !s.stillOperator(st, by) {
			return nil, ErrDenied
		}
		removed := false
		if _, ok := st.Teams[product]; ok {
			delete(st.Teams, product)
			removed = true
		}
		for slug, wt := range st.Workspaces {
			if slices.Contains(wt.Products, product) {
				wt.Products = slices.DeleteFunc(wt.Products, func(p string) bool { return p == product })
				st.Workspaces[slug] = wt
				removed = true
			}
		}
		if !removed {
			return nil, nil
		}
		return []map[string]any{{"by": by.Email, "action": "remove-product-team", "product": product}}, nil
	})
}

func (s Store) setMemberLevel(by User, product, email, level string, allowProductEditor bool) error {
	product = strings.TrimSpace(product)
	email = Normalize(email)
	level = strings.TrimSpace(level)
	return s.update(func(st *State) ([]map[string]any, error) {
		if allowProductEditor {
			if !s.canManageProduct(st, by, product) {
				return nil, ErrDenied
			}
			if st.IsOperator(email) && !st.IsOperator(by.Email) {
				return nil, ErrDenied
			}
		} else if !s.stillOperator(st, by) {
			return nil, ErrDenied
		}
		team := st.Teams[product]
		if _, on := team[email]; !on {
			return nil, inputError(fmt.Sprintf("%s is not on the %s team", email, product))
		}
		switch level {
		case "":
			delete(team, email)
			if len(team) == 0 {
				delete(st.Teams, product)
			}
		case Viewer, Editor:
			team[email] = level
		default:
			return nil, inputError(fmt.Sprintf("level %q is not viewer or editor", level))
		}
		return []map[string]any{{"by": by.Email, "action": "set-level", "email": email, "product": product, "level": level}}, nil
	})
}

func (s Store) SetLevel(by User, product, email, level string) error {
	return s.setMemberLevel(by, product, email, level, false)
}

func (s Store) SetProductMemberLevel(by User, product, email, level string) error {
	return s.setMemberLevel(by, product, email, level, true)
}

func (s Store) SetOperator(by User, email string, operator bool) error {
	email = Normalize(email)
	return s.update(func(st *State) ([]map[string]any, error) {
		if !s.stillOperator(st, by) {
			return nil, ErrDenied
		}
		i, ok := st.user(email)
		if !ok {
			return nil, fmt.Errorf("%s %w", email, ErrNoAccount)
		}
		if !operator && st.Users[i].Operator && st.operators() == 1 {
			return nil, inputError("the last Operator cannot step down: make someone else an Operator first")
		}
		st.Users[i].Operator = operator
		return []map[string]any{{"by": by.Email, "action": "set-operator", "email": email, "operator": operator}}, nil
	})
}

func (s Store) Transfer(by User, email string) error {
	email = Normalize(email)
	return s.update(func(st *State) ([]map[string]any, error) {
		if !s.stillOperator(st, by) || email == by.Email {
			return nil, ErrDenied
		}
		to, ok := st.user(email)
		if !ok {
			return nil, fmt.Errorf("%s %w", email, ErrNoAccount)
		}
		from, _ := st.user(by.Email)
		st.Users[to].Operator, st.Users[from].Operator = true, false
		return []map[string]any{{"by": by.Email, "action": "transfer-operator", "email": email}}, nil
	})
}

func (st State) Level(u User, product string) (string, bool) {
	if u.Operator {
		return Editor, true
	}
	directLvl, directOK := st.Teams[product][u.Email]
	var inheritedLvl string
	var inheritedOK bool
	if wt, ok := st.TeamOfProduct(product); ok {
		if role, onTeam := wt.Members[u.Email]; onTeam {
			inheritedLvl, inheritedOK = teamRoleToProductLevel(role)
		}
	}
	if (directOK && directLvl == Editor) || (inheritedOK && inheritedLvl == Editor) {
		return Editor, true
	}
	if (directOK && directLvl == Viewer) || (inheritedOK && inheritedLvl == Viewer) {
		return Viewer, true
	}
	return "", false
}

func IsAcceptor(u User, opener string) bool {
	return (u.Email != "" && opener == "person:"+u.Email) || (u.Operator && !strings.HasPrefix(opener, "person:"))
}

func (st State) CannotAct(u User, product string) bool {
	level, granted := st.Level(u, product)
	return !u.Operator && product != "" && (!granted || level != Editor)
}

func (st State) CanAccept(u User, product, opener string) bool {
	return IsAcceptor(u, opener) && !st.CannotAct(u, product)
}

func (s Store) InviteTester(h record.Home, by User, req, email string) (string, error) {
	email = Normalize(email)
	opener, err := Opener(h, req)
	if err != nil {
		return "", err
	}
	product, err := ProductOf(h, req)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	var link string
	err = s.update(func(st *State) ([]map[string]any, error) {
		i, exists := st.user(Normalize(by.Email))
		if !exists {
			return nil, ErrDenied
		}
		effective := st.Users[i]
		allowed := (product != "" && s.canManageProduct(st, effective, product)) ||
			(product == "" && (opener == "person:"+effective.Email || (!strings.HasPrefix(opener, "person:") && s.stillOperator(st, effective))))
		switch {
		case !allowed:
			return nil, ErrDenied
		case !validEmail(email):
			return nil, fmt.Errorf("%q is %w", email, ErrBadEmail)
		}
		if _, ok := st.user(email); !ok {
			if err := st.addUser(User{Email: email, Created: unix(s.now())}); err != nil {
				return nil, err
			}
		}
		if st.Testers == nil {
			st.Testers = map[string][]string{}
		}
		if !slices.Contains(st.Testers[req], email) {
			st.Testers[req] = append(st.Testers[req], email)
		}
		var err error
		link, err = s.link(st, email, PurposeInvite)
		return []map[string]any{{"by": by.Email, "action": "invite-tester", "email": email, "request": req}}, err
	})
	return link, err
}

func Tester(h record.Home, st State, u User, req string) (bool, error) {
	if !slices.Contains(st.Testers[req], u.Email) {
		return false, nil
	}
	events, err := h.Events(req)
	if err != nil {
		return false, err
	}
	return !slices.ContainsFunc(events, func(e record.Event) bool { return e.Type == record.EvDelivered }), nil
}

func (st State) TesterOf(u User) []string {
	var out []string
	for req, emails := range st.Testers {
		if slices.Contains(emails, u.Email) {
			out = append(out, req)
		}
	}
	slices.Sort(out)
	return out
}

func (st State) CanSee(u User, product, opener string) bool {
	if u.Operator {
		return true
	}
	if product != "" {
		_, ok := st.Level(u, product)
		return ok
	}
	return opener == "person:"+u.Email
}

func ProductNameAt(repo string) (string, error) {
	return product.NameAt(repo)
}

func ProductOf(h record.Home, req string) (string, error) {
	events, err := h.Events(req)
	if err != nil {
		return "", err
	}
	return productFromEvents(h, req, events)
}

func productNameFromState(h record.Home, req string) (string, error) {
	var conv struct {
		Product *struct {
			Name string `json:"name"`
		} `json:"product"`
	}
	err := store.LoadJSON(filepath.Join(h.RequestDir(req), "context", "state.json"), &conv)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("request %s: context state: %w", req, err)
	}
	if conv.Product != nil {
		return conv.Product.Name, nil
	}
	return "", nil
}

func productFromEvents(h record.Home, req string, events []record.Event) (string, error) {
	repo := ""
	for _, e := range events {
		if e.Type == record.EvProductBound {
			repo, _ = e.Detail["repo"].(string)
		}
	}
	if repo == "" {
		return productNameFromState(h, req)
	}
	name, err := ProductNameAt(repo)
	if err != nil {
		if connected, cerr := h.ConnectedProducts(); cerr == nil {
			cleanRepo := filepath.Clean(repo)
			for _, cp := range connected {
				if cp.Name != "" && cp.RepoDir != "" && filepath.Clean(cp.RepoDir) == cleanRepo {
					return cp.Name, nil
				}
			}
		}
		if stateName, serr := productNameFromState(h, req); serr == nil && stateName != "" {
			return stateName, nil
		}
		return "", fmt.Errorf("request %s: product at %s: %w", req, repo, err)
	}
	return name, nil
}

func openerFromEvents(events []record.Event) string {
	if len(events) == 0 {
		return ""
	}
	by, _ := events[0].Detail["opened_by"].(string)
	return by
}

func Opener(h record.Home, req string) (string, error) {
	events, err := h.Events(req)
	if err != nil {
		return "", err
	}
	return openerFromEvents(events), nil
}

func VisibleWithWarnings(h record.Home, st State, u User) (map[string]string, []error, error) {
	ids, err := h.Requests()
	if err != nil {
		return nil, nil, err
	}
	out := map[string]string{}
	var warnings []error
	for _, id := range ids {
		events, err := h.Events(id)
		if err != nil {
			warnings = append(warnings, fmt.Errorf("request %s: %w", id, err))
			if u.Operator {
				out[id] = ""
			}
			continue
		}
		p, err := productFromEvents(h, id, events)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			warnings = append(warnings, err)
			if u.Operator {
				out[id] = ""
			}
			continue
		}
		if st.CanSee(u, p, openerFromEvents(events)) {
			out[id] = p
		}
	}
	return out, warnings, nil
}

func Visible(h record.Home, st State, u User) (map[string]string, error) {
	visible, _, err := VisibleWithWarnings(h, st, u)
	return visible, err
}
