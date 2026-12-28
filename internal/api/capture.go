package api

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"

	"todone-web-api/internal/auth"
	"todone-web-api/internal/devskin"
	"todone-web-api/internal/store"
	"todone-web-api/internal/version"
)

// captureTargets lists the lists a link can be saved to.
func (s *Server) captureTargets(w http.ResponseWriter, r *http.Request) {
	ts, err := s.store.CaptureTargets(r.Context(), auth.User(r.Context()).ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	// What the person chose for shared things, so the browser extension (which only has a connection code) can do
	// the same as the phone: save straight to the default list, or ask.
	sh, err := s.store.ShareSettings(r.Context(), auth.User(r.Context()).ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lists": ts, "defaultList": sh.ListID, "ask": sh.Ask})
}

// shareSettingsGet and shareSettingsPut: where shared things go. Signed-in browser only (a connection code can
// read the choice through captureTargets, but cannot change it).
func (s *Server) shareSettingsGet(w http.ResponseWriter, r *http.Request) {
	sh, err := s.store.ShareSettings(r.Context(), auth.User(r.Context()).ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sh)
}

func (s *Server) shareSettingsPut(w http.ResponseWriter, r *http.Request) {
	var in store.ShareSettings
	if !decode(w, r, &in) {
		return
	}
	if err := s.store.SaveShareSettings(r.Context(), auth.User(r.Context()).ID, in); err != nil {
		if errors.Is(err, store.ErrBadRequest) {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

// answerAdded replies to something that adds tasks: 201, or 200 when it had been added already.
func answerAdded(w http.ResponseWriter, res any, duplicate bool, err error) {
	switch {
	case errors.Is(err, store.ErrBadRequest):
		writeErr(w, http.StatusBadRequest, err.Error())
	case err != nil:
		storeErr(w, err)
	case duplicate:
		writeJSON(w, http.StatusOK, res)
	default:
		writeJSON(w, http.StatusCreated, res)
	}
}

// capture saves one link as a task at the top of a list (see store.Capture).
func (s *Server) capture(w http.ResponseWriter, r *http.Request) {
	var req store.CaptureReq
	if !decode(w, r, &req) {
		return
	}
	res, err := s.store.Capture(r.Context(), auth.User(r.Context()).ID, req)
	answerAdded(w, res, res.Duplicate, err)
}

// say adds what a sentence asks for: "Add milk, eggs and bread to shoprite groceries" (see store.CaptureSay).
func (s *Server) say(w http.ResponseWriter, r *http.Request) {
	var req store.SayReq
	if !decode(w, r, &req) {
		return
	}
	res, err := s.store.CaptureSay(r.Context(), auth.User(r.Context()).ID, req)
	answerAdded(w, res, res.Duplicate, err)
}

// sayUndo takes back what a spoken sentence added (for when it was heard wrong).
func (s *Server) sayUndo(w http.ResponseWriter, r *http.Request) {
	n, err := s.store.UndoSay(r.Context(), auth.User(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, store.ErrBadRequest) {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"removed": n})
}

// export downloads everything the person can see as JSON. A signed-in browser only: a capture token cannot read.
func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	out, err := s.store.ExportAll(r.Context(), auth.User(r.Context()).ID, version.Version)
	if err != nil {
		storeErr(w, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="todone-export.json"`)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// ---- capture tokens (the signed-in browser only; a token cannot manage tokens) ----

func (s *Server) tokensList(w http.ResponseWriter, r *http.Request) {
	ts, err := s.store.Tokens(r.Context(), auth.User(r.Context()).ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": ts})
}

// tokenEvents is the person's own key history: when each key was made, first used and deleted, and from where.
func (s *Server) tokenEvents(w http.ResponseWriter, r *http.Request) {
	evs, err := s.store.KeyEvents(r.Context(), auth.User(r.Context()).ID, 100)
	if err != nil {
		storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": evs})
}

func (s *Server) tokensCreate(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Label  string   `json:"label"`
		Scopes []string `json:"scopes"`
		// Lists limits the key to these lists (null or left out: every list the person can see).
		Lists []string `json:"lists"`
	}
	if !decode(w, r, &b) {
		return
	}
	secret, t, err := s.store.CreateKey(r.Context(), auth.User(r.Context()).ID, store.KeyIn{Label: b.Label, Scopes: b.Scopes, Lists: b.Lists})
	if err != nil {
		if errors.Is(err, store.ErrKeyLimit) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error(), "code": "key_limit"})
			return
		}
		if errors.Is(err, store.ErrBadRequest) {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		storeErr(w, err)
		return
	}
	// The secret is shown this once; only its hash is kept.
	writeJSON(w, http.StatusCreated, map[string]any{"token": secret, "item": t})
}

func (s *Server) tokensDelete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad id")
		return
	}
	if err := s.store.DeleteToken(r.Context(), auth.User(r.Context()).ID, id); err != nil {
		storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- the browser extension, served from the app itself ----

// extensionZip packs the extension folder (web/public/extension, built into the
// app at /extension/) so it can be downloaded and installed with "Load unpacked".
// There is no web store: the app is where the extension is installed and updated from.
func (s *Server) extensionZip(w http.ResponseWriter, r *http.Request) {
	sub, err := fs.Sub(s.app, "extension")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if _, err := fs.Stat(sub, "manifest.json"); err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	// The dev instance's extension unpacks into a folder of its own. Chrome tells unpacked extensions apart by their
	// folder, so one that unpacked over production's would silently replace it instead of sitting beside it.
	root := "todone-extension"
	if s.dev {
		root += "-dev"
	}
	h.Set("Content-Disposition", `attachment; filename="`+root+`.zip"`)
	h.Set("Cache-Control", "no-cache")
	zw := zip.NewWriter(w)
	defer zw.Close()
	// Pre-fill the popup with this server's address, so it only asks for the code.
	if f, err := zw.Create(root + "/config.json"); err == nil {
		cfg, _ := json.Marshal(map[string]string{"server": s.origin})
		_, _ = f.Write(cfg)
	}
	_ = fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		from := p
		if s.dev {
			// The dev instance's extension wears the red tick, like its app, so the two are never mixed up in the
			// toolbar. The red copies are put where the normal ones are, and are not shipped a second time.
			if strings.HasPrefix(p, devskin.IconDir) {
				return nil
			}
			from = devskin.Icon(p, func(n string) bool { st, err := fs.Stat(sub, n); return err == nil && !st.IsDir() })
		}
		b, err := fs.ReadFile(sub, from)
		if err != nil {
			return err
		}
		if s.dev && p == "manifest.json" {
			if b, err = devskin.ExtensionManifest(b); err != nil {
				return err
			}
		}
		f, err := zw.Create(path.Join(root, p))
		if err != nil {
			return err
		}
		_, err = f.Write(b)
		return err
	})
}
