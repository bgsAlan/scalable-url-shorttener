package admin

import (
	"context"
	"testing"

	"scalable-url-shortener/backend/internal/auth"
)

type memAbuseRepo struct {
	reports map[string]AbuseReport
}

func (m *memAbuseRepo) FindShortURLIDByCode(_ context.Context, code string) (*string, error) {
	if code == "badlink" {
		id := "l1"
		return &id, nil
	}
	return nil, nil
}

func (m *memAbuseRepo) CreateReport(_ context.Context, rep AbuseReport, _ string) (AbuseReport, error) {
	rep.ID = "rep-1"
	rep.Status = "pending"
	m.reports[rep.ID] = rep
	return rep, nil
}

func (m *memAbuseRepo) ListReports(_ context.Context, _, _ string) ([]AbuseReport, AbuseSummary, error) {
	out := make([]AbuseReport, 0, len(m.reports))
	for _, r := range m.reports {
		out = append(out, r)
	}
	return out, AbuseSummary{Total: len(out)}, nil
}

func (m *memAbuseRepo) MarkReviewing(_ context.Context, id, _ string) (AbuseReport, error) {
	r, ok := m.reports[id]
	if !ok {
		return AbuseReport{}, ErrReportNotFound
	}
	r.Status = "reviewing"
	m.reports[id] = r
	return r, nil
}

func (m *memAbuseRepo) ResolveReport(_ context.Context, id, _, status, note string) (AbuseReport, error) {
	r, ok := m.reports[id]
	if !ok {
		return AbuseReport{}, ErrReportNotFound
	}
	r.Status = status
	r.ResolutionNote = note
	m.reports[id] = r
	return r, nil
}

func TestAbuseReportWorkflow(t *testing.T) {
	linkRepo := &memLinkModRepo{
		links: map[string]ModeratedLink{
			"l1": {ID: "l1", Code: "badlink", OriginalURL: "http://phish.test", IsActive: true},
		},
	}
	linkMod := NewLinkModerationService(linkRepo)
	abuseRepo := &memAbuseRepo{reports: make(map[string]AbuseReport)}
	svc := NewAbuseService(abuseRepo, linkMod)

	rep, err := svc.Submit(context.Background(), SubmitAbuseReportRequest{
		Code:          "https://ringkas.id/s/badlink?ref=x",
		Reason:        "phishing",
		Details:       "Fake login page",
		ReporterEmail: "user@example.com",
	}, "1.2.3.4")
	if err != nil {
		t.Fatalf("submit failed: %v", err)
	}
	if rep.Code != "badlink" || rep.Status != "pending" {
		t.Fatalf("unexpected report: %+v", rep)
	}

	rev, err := svc.Review(context.Background(), "admin-1", auth.RoleAdmin, rep.ID, "1.2.3.4")
	if err != nil || rev.Status != "reviewing" {
		t.Fatalf("review failed: %+v %v", rev, err)
	}

	res, err := svc.Resolve(context.Background(), "admin-1", auth.RoleAdmin, rep.ID, ResolveAbuseReportRequest{
		Action:    "resolved",
		Note:      "Confirmed phishing",
		BlockLink: true,
	}, "1.2.3.4")
	if err != nil || res.Status != "resolved" || !res.LinkBlocked {
		t.Fatalf("resolve failed: %+v %v", res, err)
	}
	if !linkRepo.links["l1"].IsBlocked {
		t.Fatal("expected reported link to be blocked upon resolution")
	}
}
