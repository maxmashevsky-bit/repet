package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"tutor-platform/services/core/internal/domain"
)

func (s *Server) familyBilling(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	accounts, err := s.store.FamilyBillingAccounts(r.Context(), actor, chi.URLParam(r, "studentID"))
	catalogRespond(w, http.StatusOK, accounts, err)
}

func (s *Server) familyPaymentHistory(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	offset, err := pageOffset(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	page, err := s.store.FamilyPayments(r.Context(), actor, chi.URLParam(r, "relationID"), offset)
	catalogRespond(w, http.StatusOK, page, err)
}

func (s *Server) requestFamilyPayment(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var input domain.FamilyPaymentInput
	r.Body = http.MaxBytesReader(w, r.Body, 704<<10)
	if err := decodeJSON(r, &input); err != nil {
		WriteError(w, err)
		return
	}
	id, err := s.store.RequestFamilyPayment(r.Context(), actor, chi.URLParam(r, "relationID"), input)
	catalogRespond(w, http.StatusCreated, map[string]string{"id": id}, err)
}

func (s *Server) pendingFamilyPayments(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	offset, err := pageOffset(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	page, err := s.store.PendingFamilyPayments(r.Context(), actor, offset)
	catalogRespond(w, http.StatusOK, page, err)
}

func (s *Server) familyPaymentReceipt(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	data, contentType, err := s.store.FamilyPaymentReceipt(r.Context(), actor, chi.URLParam(r, "paymentID"))
	if err != nil {
		WriteError(w, err)
		return
	}
	var filename string
	switch contentType {
	case "image/png":
		filename = "receipt.png"
	case "image/jpeg":
		filename = "receipt.jpg"
	default:
		WriteError(w, ErrInternal)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	_, _ = w.Write(data) // #nosec G705 -- Only normalized PNG/JPEG can be downloaded with attachment and nosniff headers.
}

func (s *Server) decideFamilyPayment(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var input domain.PaymentDecision
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := decodeJSON(r, &input); err != nil {
		WriteError(w, err)
		return
	}
	err = s.billing.Reconcile(r.Context(), actor, chi.URLParam(r, "paymentID"), input)
	catalogRespond(w, http.StatusOK, map[string]string{"status": input.Status}, err)
}

func (s *Server) setBillingSettings(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var input domain.BillingSettings
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err = decodeJSON(r, &input); err != nil {
		WriteError(w, err)
		return
	}
	err = s.store.SetBillingSettings(r.Context(), actor, chi.URLParam(r, "relationID"), input)
	catalogRespond(w, http.StatusOK, map[string]bool{"saved": err == nil}, err)
}

func (s *Server) requestRefund(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var input struct{}
	if err := decodeJSON(r, &input); err != nil {
		WriteError(w, err)
		return
	}
	if err := s.store.RequestRefund(r.Context(), actor, chi.URLParam(r, "paymentID")); err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]string{"status": "requested"})
}

func (s *Server) listRefundRequests(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	offset, err := pageOffset(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	requests, err := s.store.ListRefundRequests(r.Context(), actor, offset)
	catalogRespond(w, http.StatusOK, requests, err)
}

func (s *Server) resolveRefund(w http.ResponseWriter, r *http.Request) {
	actor, err := s.currentUser(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var input domain.RefundResolution
	if err := decodeJSON(r, &input); err != nil {
		WriteError(w, err)
		return
	}
	if err := s.billing.ResolveRefund(r.Context(), actor, chi.URLParam(r, "paymentID"), input); err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]string{"status": "resolved"})
}
