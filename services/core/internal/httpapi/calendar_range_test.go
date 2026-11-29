package httpapi

import (
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

func TestCalendarRangeQuery(t *testing.T) {
	valid := url.Values{"from": {"2032-03-01T00:00:00+03:00"}, "to": {"2032-03-08T00:00:00+03:00"}}
	from, to, offset, err := calendarRangeQuery(httptest.NewRequest("GET", "/?"+valid.Encode(), nil))
	if err != nil || offset != 0 || to.Sub(from) != 7*24*time.Hour || from.Hour() != 0 {
		t.Fatal(from, to, offset, err)
	}
	for _, change := range []url.Values{
		{"from": {"2032-03-01"}}, {"to": {"invalid"}}, {"from": {""}}, {"to": {""}},
		{"to": {"2032-03-01T00:00:00+03:00"}}, {"to": {"2032-06-03T00:00:00+03:00"}},
		{"offset": {"-1"}}, {"offset": {"100001"}}, {"offset": {"1.5"}},
		{"from": {valid.Get("from"), valid.Get("from")}},
		{"role": {"admin"}}, {"organization_id": {"foreign"}}, {"owner_id": {"foreign"}},
		{"created_by": {"foreign"}}, {"permissions": {"all"}}, {"lesson_id": {"foreign"}}, {"limit": {"101"}},
	} {
		query := url.Values{"from": {valid.Get("from")}, "to": {valid.Get("to")}}
		for key, values := range change {
			query[key] = values
		}
		if _, _, _, err := calendarRangeQuery(httptest.NewRequest("GET", "/?"+query.Encode(), nil)); err == nil {
			t.Fatalf("accepted %s", query.Encode())
		}
	}
}

func TestCalendarRangeRouteRequiresActor(t *testing.T) {
	r := chi.NewRouter()
	(&Server{}).calendarRoutes(r)
	response := httptest.NewRecorder()
	r.ServeHTTP(response, httptest.NewRequest("GET", "/api/v1/calendar/lessons", nil))
	if response.Code != 401 {
		t.Fatal(response.Code, response.Body.String())
	}
}
