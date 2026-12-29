package http

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"

	"github.com/deploykitdev/deploykit"
)

const logoCSP = "default-src 'none'; style-src 'unsafe-inline'; sandbox"

type templateLogo struct {
	path string
	svg  func(t *deploykit.Template) string
}

var (
	lightLogo = templateLogo{path: "logo", svg: func(t *deploykit.Template) string { return t.Logo }}
	darkLogo  = templateLogo{path: "logo-dark", svg: func(t *deploykit.Template) string { return t.LogoDark }}
)

func (l templateLogo) version(t *deploykit.Template) string {
	sum := sha256.Sum256([]byte(l.svg(t)))
	return hex.EncodeToString(sum[:8])
}

func (l templateLogo) url(t *deploykit.Template) string {
	if l.svg(t) == "" {
		return ""
	}
	return "/api/catalog/" + t.Slug + "/" + l.path + "?v=" + l.version(t)
}

type templateLogos struct {
	LogoURL     string `json:"logoUrl"`
	LogoDarkURL string `json:"logoDarkUrl,omitempty"`
}

func newTemplateLogos(t *deploykit.Template) templateLogos {
	return templateLogos{LogoURL: lightLogo.url(t), LogoDarkURL: darkLogo.url(t)}
}

func handleCatalogView(logger *slog.Logger, catalog deploykit.CatalogService) http.Handler {
	type service struct {
		Name    string                  `json:"name"`
		About   string                  `json:"about,omitempty"`
		Kind    deploykit.ContainerKind `json:"kind,omitempty"`
		Image   string                  `json:"image"`
		RunOnce bool                    `json:"runOnce,omitempty"`
	}
	type template struct {
		Slug     string `json:"slug"`
		Name     string `json:"name"`
		Tagline  string `json:"tagline"`
		Category string `json:"category"`
		Version  string `json:"version"`
		License  string `json:"license"`
		templateLogos
		RecommendedMemory int64                      `json:"recommendedMemory"`
		Domains           []deploykit.TemplateDomain `json:"domains,omitempty"`
		Needs             []deploykit.TemplateNeed   `json:"needs,omitempty"`
		Services          []service                  `json:"services"`
	}
	type response struct {
		Categories []deploykit.TemplateCategory `json:"categories"`
		Templates  []template                   `json:"templates"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, err := catalog.FindCatalog(r.Context())
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		resp := response{Categories: list.Categories, Templates: make([]template, len(list.Templates))}
		for i, t := range list.Templates {
			services := make([]service, len(t.Containers))
			for j, c := range t.Containers {
				services[j] = service{Name: c.Name, About: c.About, Kind: c.Kind, Image: c.Image, RunOnce: c.RunOnce}
			}
			resp.Templates[i] = template{
				Slug:              t.Slug,
				Name:              t.Name,
				Tagline:           t.Tagline,
				Category:          t.Category,
				Version:           t.Version,
				License:           t.License,
				templateLogos:     newTemplateLogos(t),
				RecommendedMemory: t.RecommendedMemory,
				Domains:           t.Domains,
				Needs:             t.Needs,
				Services:          services,
			}
		}
		if err := encodeGzipped(w, r, http.StatusOK, resp); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleTemplateView(logger *slog.Logger, catalog deploykit.CatalogService) http.Handler {
	type response struct {
		*deploykit.Template
		templateLogos
		CategoryTitle string `json:"categoryTitle"`
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, err := catalog.FindCatalog(r.Context())
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		t, err := list.FindTemplate(r.PathValue("template"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		resp := response{Template: t, templateLogos: newTemplateLogos(t), CategoryTitle: list.CategoryTitle(t.Category)}
		if err := encodeGzipped(w, r, http.StatusOK, resp); err != nil {
			logger.ErrorContext(r.Context(), "encode response", "err", err)
		}
	})
}

func handleTemplateLogoView(logger *slog.Logger, catalog deploykit.CatalogService, logo templateLogo) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, err := catalog.FindCatalog(r.Context())
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		t, err := list.FindTemplate(r.PathValue("template"))
		if err != nil {
			writeError(w, r, logger, err)
			return
		}
		svg := logo.svg(t)
		if svg == "" {
			writeError(w, r, logger, deploykit.Errorf(deploykit.ENOTFOUND, "File not found."))
			return
		}
		h := w.Header()
		h.Set("Content-Type", "image/svg+xml")
		h.Set("Content-Security-Policy", logoCSP)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-cache")
		if r.URL.Query().Get("v") == logo.version(t) {
			h.Set("Cache-Control", "private, max-age=31536000, immutable")
		}
		if _, err := io.WriteString(w, svg); err != nil {
			logger.InfoContext(r.Context(), "send logo", "app", t.Slug, "err", err)
		}
	})
}
