// Package adminaccess grants narrowly scoped access without changing a user's auth role.
package adminaccess

import (
	"context"
	"net/http"
	"strconv"
	"strings"
)

const (
	OpsBoard        = "/api/v1/webmaster/ops-board"
	BusinessReport  = "/api/v1/webmaster/business-report"
	VersionStatus   = "/api/v1/webmaster/version-status"
	ConfigRelease   = "/api/v1/webmaster/config-release"
	CutOrders       = "/api/v1/webmaster/cut-orders"
	CutBilling      = "/api/v1/webmaster/cut-billing"
	CutProgress     = "/api/v1/webmaster/cut-progress"
	DraftCompile    = "/api/v1/webmaster/config-drafts/compile"
	DraftReferences = "/api/v1/webmaster/config-drafts/references"

	Resources     = "/api/v1/webmaster/resources"
	PriceRules    = "/api/v1/webmaster/feature-prices"
	PricePreview  = PriceRules + "/preview"
	Features      = "/api/v1/webmaster/features"
	Applications  = "/api/v1/webmaster/applications"
	WalletChanges = "/api/v1/webmaster/wallet/changes"
	Finance       = "/api/v1/webmaster/recharge/finance"
	ManualReviews = "/api/v1/webmaster/recharge/reviews"
	Self          = "/api/v1/webmaster/access"
	Roles         = "/api/v1/webmaster/roles"
	Audit         = "/api/v1/webmaster/audit"
	Export        = Audit + "/export"
)

type rule struct{ roles, methods string }

// Exact paths only. No delegation through prefixes, action names or client role claims.
var rules = map[string]rule{
	OpsBoard:        {"finance support content ai release", "GET"},
	BusinessReport:  {"finance", "GET"},
	VersionStatus:   {"release", "GET"},
	ConfigRelease:   {"release", "GET POST"},
	CutOrders:       {"finance", "GET"},
	CutBilling:      {"finance", "GET POST"},
	CutProgress:     {"ai", "GET"},
	DraftCompile:    {"ai", "POST"},
	DraftReferences: {"ai", "GET"},

	Resources:     {"content release ai finance", "GET"},
	PriceRules:    {"finance ai", "GET PUT"},
	PricePreview:  {"finance ai", "POST"},
	Features:      {"release ai", "GET PUT"},
	Applications:  {"release", "GET PUT"},
	Finance:       {"finance", "GET"},
	ManualReviews: {"finance", "GET POST"},
	WalletChanges: {"finance", "GET POST"},
	Self:          {"finance support ai content release", "GET"},
	Roles:         {"", "GET PUT"}, Audit: {"", "GET"}, Export: {"", "GET"},
	"/api/v1/webmaster/events":                {"support finance", "GET"},
	"/api/v1/webmaster/users/workspace":       {"support finance", "GET"},
	"/api/v1/webmaster/users/board":           {"support finance", "GET"},
	"/api/v1/webmaster/contact/tickets":       {"support", "GET POST"},
	"/api/v1/webmaster/support/sessions":      {"support", "GET"},
	"/api/v1/webmaster/support/messages":      {"support", "GET"},
	"/api/v1/webmaster/support/reply":         {"support", "POST"},
	"/api/v1/webmaster/support/status":        {"support", "POST"},
	"/api/v1/webmaster/support/upload":        {"support", "POST"},
	"/api/v1/webmaster/bugs":                  {"support", "GET POST"},
	"/api/v1/webmaster/announcements":         {"content", "GET POST DELETE"},
	"/api/v1/webmaster/contact/config":        {"content", "GET POST PUT"},
	"/api/v1/admin/membership/grant":          {"finance", "POST"},
	"/api/v1/admin/membership/catalog":        {"finance", "GET POST PUT"},
	"/api/v1/portal/admin/membership/grant":   {"finance", "POST"},
	"/api/v1/portal/admin/membership/catalog": {"finance", "GET POST PUT"},
	"/api/v1/site-admin/payment-ledger":       {"finance", "GET"},
	"/api/v1/site-admin/releases":             {"release", "GET POST PUT"},
	"/api/v1/site-admin/releases/upload":      {"release", "POST"},
	"/api/v1/site-admin/download-logs":        {"release", "GET"},
	"/api/v1/cut/admin/route-health":          {"ai", "GET POST"},
	"/api/v1/cut/admin/legacy-routes/delete":  {"super", "POST"},
	"/api/v1/cut/admin/model-binding":         {"ai", "PUT"},
	"/api/v1/cut/admin/workflows":             {"ai", "GET PUT"},
	"/api/v1/cut/admin/edit-skills":           {"ai", "GET PUT"},
	"/api/v1/cut/admin/routes":                {"ai", "GET PUT"},
	"/api/v1/cut/admin/channels":              {"ai", "GET PUT"},
}

func contains(list, value string) bool {
	for _, v := range strings.Fields(list) {
		if v == value {
			return true
		}
	}
	return false
}

func protected(path, method string) bool {
	switch path {
	case "/api/v1/membership/redeem/generate", "/api/v1/chat/burst", "/api/v1/studio/bug-reports/reply":
		return true
	case "/api/v1/studio/announcements":
		return method == "POST"
	}
	return strings.HasPrefix(path, "/api/v1/") && (strings.Contains(path, "/admin/") || strings.HasPrefix(path, "/api/v1/webmaster/") || strings.HasPrefix(path, "/api/v1/site-admin/"))
}

type scopeKey struct{}
type scope struct {
	actor, path, method, role string
	delegated                 bool
	diff                      Diff
}

func scoped(r *http.Request) *scope {
	s, _ := r.Context().Value(scopeKey{}).(*scope)
	if s == nil || s.path != r.URL.Path || s.method != r.Method {
		return nil
	}
	return s
}

// BoardRead mirrors the source endpoint's GET permission on the authenticated overview.
func BoardRead(r *http.Request, path string) bool {
	s := scoped(r)
	rule, ok := rules[path]
	return s != nil && s.path == OpsBoard && s.method == "GET" && ok && contains(rule.methods, "GET") && (s.role == "super" || contains(rule.roles, s.role))
}

// Granted checks the authenticated ID again at each existing service boundary.
func Granted(r *http.Request, id string) bool {
	s := scoped(r)
	return s != nil && s.delegated && s.actor == id
}

func withScope(r *http.Request, s *scope) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), scopeKey{}, s))
}

// GrantDiff accepts only the applied numeric deltas and canonical target, never the note.
func GrantDiff(r *http.Request, target string, points, bonusFen int64, month bool) {
	if s := scoped(r); s != nil {
		s.diff = Diff{TargetID: target, Points: points, BonusFen: bonusFen, Month: month}
	}
}

// RevisionDiff stores version numbers, never the underlying configuration.
func RevisionDiff(r *http.Request, old, next int64) {
	if s := scoped(r); s != nil {
		s.diff = Diff{Before: strconv.FormatInt(old, 10), After: strconv.FormatInt(next, 10), Redacted: true}
	}
}

// ApplicationDiff identifies the approved registry row without logging free text.
func ApplicationDiff(r *http.Request, id string, revision int64) {
	RevisionDiff(r, revision, revision+1)
	if s := scoped(r); s != nil {
		s.diff.TargetID = id
	}
}

// TargetDiff names the affected account only; the caller's payload is never recorded.
func TargetDiff(r *http.Request, target string) {
	if s := scoped(r); s != nil {
		s.diff = Diff{TargetID: target, Redacted: true}
	}
}

func StateDiff(r *http.Request, state string) {
	if s := scoped(r); s != nil && contains("draft published inactive active open waiting_admin replied resolved", state) {
		s.diff = Diff{After: state, Redacted: true}
	}
}

// ReceiptDiff omits the bank reference, contact, and free-text rejection reason.
func ReceiptDiff(r *http.Request, target, order, status string, fen, points int64) {
	if s := scoped(r); s != nil {
		s.diff = Diff{TargetID: target, OrderID: order, After: status, ReceivedFen: fen, Points: points, Redacted: true}
	}
}

// WalletDiff records server-derived amounts, never notes or external refund receipts.
func WalletDiff(r *http.Request, uid, ledger, order, kind string, micros, refund int64, replay bool) {
	if s := scoped(r); s != nil {
		if replay {
			micros, refund = 0, 0
		}
		s.diff = Diff{TargetID: uid, LedgerID: ledger, OrderID: order, After: kind, Micros: micros, RefundFen: refund, Replay: replay, Redacted: true}
	}
}
