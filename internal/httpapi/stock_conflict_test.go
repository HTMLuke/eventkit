package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"eventkit/internal/domain"
)

func TestRespondReturnsStructuredStockConflict(t *testing.T) {
	conflict := domain.StockConflict{
		EventID: "event-1", EventName: "Festival",
		MaterialID: "material-1", MaterialName: "LED",
		Needed: 8, Available: 6, Missing: 2,
		DirectIndividualBooking: true,
		DirectBookings: []domain.DirectBooking{{
			PackingLineID: "line-1", EventID: "event-2", EventName: "Other event", Quantity: 4,
		}},
	}
	recorder := httptest.NewRecorder()
	respond(slog.New(slog.NewTextHandler(io.Discard, nil)), recorder, nil, &domain.StockConflictError{
		Conflicts: []domain.StockConflict{conflict},
	}, http.StatusCreated)

	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusConflict)
	}
	var response struct {
		Error     string                 `json:"error"`
		Conflicts []domain.StockConflict `json:"conflicts"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.Conflicts) != 1 {
		t.Fatalf("conflicts = %d, want 1", len(response.Conflicts))
	}
	got := response.Conflicts[0]
	if got.Needed != 8 || got.Available != 6 || got.Missing != 2 || !got.DirectIndividualBooking {
		t.Fatalf("unexpected conflict details: %+v", got)
	}
	if len(got.DirectBookings) != 1 || got.DirectBookings[0].PackingLineID != "line-1" {
		t.Fatalf("unexpected direct bookings: %+v", got.DirectBookings)
	}
}
