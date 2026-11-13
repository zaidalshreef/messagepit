package server

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/coreydaley/messagepit/config"
	"github.com/gorilla/mux"
)

// registerPWARoutes exposes public install and sign-in assets, never user data.
func registerPWARoutes(router *mux.Router) {
	for _, name := range []string{"theme.js", "auth-language.js"} {
		router.HandleFunc(config.Webroot+name, embedController).Methods(http.MethodGet, http.MethodHead)
	}
	for _, name := range []string{"devlab-font-regular.woff2", "devlab-font-semibold.woff2", "devlab-arabic-regular.woff2", "devlab-arabic-semibold.woff2"} {
		router.HandleFunc(config.Webroot+name, middleWareFunc(embedController)).Methods(http.MethodGet, http.MethodHead)
	}
	router.HandleFunc(config.Webroot+"manifest.webmanifest", pwaManifest).Methods(http.MethodGet, http.MethodHead)
	router.HandleFunc(config.Webroot+"service-worker.js", pwaServiceWorker).Methods(http.MethodGet, http.MethodHead)
	for _, name := range []string{"pwa-icon-192.png", "pwa-icon-512.png"} {
		router.HandleFunc(config.Webroot+name, embedController).Methods(http.MethodGet, http.MethodHead)
	}
}

func pwaManifest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodHead {
		return
	}
	type icon struct {
		Src   string `json:"src"`
		Sizes string `json:"sizes"`
		Type  string `json:"type"`
	}
	manifest := struct {
		Name            string `json:"name"`
		ShortName       string `json:"short_name"`
		ID              string `json:"id"`
		Scope           string `json:"scope"`
		StartURL        string `json:"start_url"`
		Display         string `json:"display"`
		BackgroundColor string `json:"background_color"`
		ThemeColor      string `json:"theme_color"`
		Icons           []icon `json:"icons"`
	}{
		Name: "MIM DevLab", ShortName: "MIM DevLab", ID: config.Webroot, Scope: config.Webroot,
		StartURL: config.Webroot, Display: "standalone", BackgroundColor: "#f6f6f7", ThemeColor: "#413258",
		Icons: []icon{
			{Src: fmt.Sprintf("%spwa-icon-192.png?%s", config.Webroot, uiAssetRevision), Sizes: "192x192", Type: "image/png"},
			{Src: fmt.Sprintf("%spwa-icon-512.png?%s", config.Webroot, uiAssetRevision), Sizes: "512x512", Type: "image/png"},
		},
	}
	_ = json.NewEncoder(w).Encode(manifest)
}

func pwaServiceWorker(w http.ResponseWriter, r *http.Request) {
	worker, err := distFS.ReadFile("ui/service-worker.js")
	if err != nil {
		http.Error(w, "Service worker unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodHead {
		_, _ = w.Write(worker)
	}
}
