package apiv1

import (
	"context"
	"errors"
	"net/http"

	"github.com/coreydaley/messagepit/internal/htmlcheck"
	"github.com/coreydaley/messagepit/internal/storage"
	"github.com/coreydaley/messagepit/internal/websession"
	"github.com/gorilla/mux"
)

// Bound concurrent message reads and HTML parsing in both inbox modes.
var imageAlternativeSlots = make(chan struct{}, 4)

// EmailImageAlternatives inspects the HTML of a standalone captured email.
func EmailImageAlternatives(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id := mux.Vars(r)["id"]
	if id == "latest" {
		var err error
		id, err = storage.LatestID(r)
		if err != nil {
			http.NotFound(w, r)
			return
		}
	}
	imageAlternatives(w, r, id, nil, htmlcheck.InspectImageAlternatives)
}

// EnvironmentEmailImageAlternatives inspects an email in its authorized environment.
func EnvironmentEmailImageAlternatives(w http.ResponseWriter, r *http.Request) {
	environmentEmailImageAlternatives(w, r, htmlcheck.InspectImageAlternatives)
}

func environmentEmailImageAlternatives(w http.ResponseWriter, r *http.Request, inspect func(context.Context, string) (htmlcheck.ImageAlternatives, error)) {
	w.Header().Set("Cache-Control", "no-store")
	id, ok := scopedRecord(w, r)
	if !ok {
		return
	}
	imageAlternatives(w, r, id, func() bool { return recheckScopedRecord(w, r) }, inspect)
}

func imageAlternatives(w http.ResponseWriter, r *http.Request, id string, authorize func() bool, inspect func(context.Context, string) (htmlcheck.ImageAlternatives, error)) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	if lifetime := websession.Lifetime(ctx); lifetime != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		stop := context.AfterFunc(lifetime, cancel)
		defer func() { stop(); cancel() }()
	}
	select {
	case <-ctx.Done():
		http.NotFound(w, r)
		return
	case imageAlternativeSlots <- struct{}{}:
		defer func() { <-imageAlternativeSlots }()
	default:
		if authorize != nil && !authorize() {
			return
		}
		if ctx.Err() != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Retry-After", "1")
		http.Error(w, "Image check is busy; retry the request", http.StatusServiceUnavailable)
		return
	}
	message, err := storage.ReadMessageContext(ctx, id)
	if authorize != nil && !authorize() {
		return
	}
	if err != nil {
		if errors.Is(err, storage.ErrUnreadableCapture) {
			groupError(w, err)
		} else {
			http.NotFound(w, r)
		}
		return
	}
	result, err := inspect(ctx, message.HTML)
	if authorize != nil && !authorize() {
		return
	}
	if ctx.Err() != nil {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "Unable to inspect image alternatives", http.StatusInternalServerError)
		return
	}
	groupJSON(w, http.StatusOK, result)
}
