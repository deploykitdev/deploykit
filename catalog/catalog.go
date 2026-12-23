package catalog

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/deploykitdev/deploykit"
)

const (
	categoriesFile = "catalog.yaml"
	appsDir        = "apps"
	maxYAMLLen     = 256 << 10
)

const notInCatalog deploykit.Text = "The catalog has no app with this name."

type Catalog struct {
	fsys       fs.FS
	categories []deploykit.TemplateCategory
}

func Read(fsys fs.FS) (*Catalog, error) {
	var doc struct {
		Categories map[string]string `yaml:"categories"`
	}
	if _, err := readYAML(fsys, categoriesFile, &doc); err != nil {
		return nil, err
	}
	c := &Catalog{fsys: fsys}
	for id, title := range doc.Categories {
		if title == "" {
			return nil, fmt.Errorf("%s: category %q has no title", categoriesFile, id)
		}
		c.categories = append(c.categories, deploykit.TemplateCategory{ID: id, Title: title})
	}
	slices.SortFunc(c.categories, func(a, b deploykit.TemplateCategory) int { return strings.Compare(a.Title, b.Title) })
	return c, nil
}

type SkippedTemplates map[string]error

func (c *Catalog) FindTemplates() (*deploykit.Catalog, SkippedTemplates, error) {
	slugs, err := c.Slugs()
	if err != nil {
		return nil, nil, err
	}
	list := &deploykit.Catalog{Categories: c.categories}
	skipped := SkippedTemplates{}
	for _, slug := range slugs {
		t, err := c.FindTemplate(slug)
		if err != nil {
			skipped[slug] = err
			continue
		}
		list.Templates = append(list.Templates, t)
	}
	if len(list.Templates) == 0 {
		return nil, nil, fmt.Errorf("no app can be read: %w", errors.Join(slices.Collect(maps.Values(skipped))...))
	}
	slices.SortFunc(list.Templates, func(a, b *deploykit.Template) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return list, skipped, nil
}

func (c *Catalog) Slugs() ([]string, error) {
	entries, err := fs.ReadDir(c.fsys, appsDir)
	if err != nil {
		return nil, err
	}
	var slugs []string
	for _, e := range entries {
		if e.IsDir() {
			slugs = append(slugs, e.Name())
		}
	}
	return slugs, nil
}

func (c *Catalog) FindTemplate(slug string) (*deploykit.Template, error) {
	if !fs.ValidPath(slug) {
		return nil, deploykit.Errorf(deploykit.ENOTFOUND, notInCatalog)
	}
	dir, err := fs.Sub(c.fsys, appsDir+"/"+slug)
	if err != nil {
		return nil, err
	}
	if _, err := fs.Stat(dir, "."); errors.Is(err, fs.ErrNotExist) {
		return nil, deploykit.Errorf(deploykit.ENOTFOUND, notInCatalog)
	} else if err != nil {
		return nil, err
	}

	var v deploykit.Invalid
	t, err := readTemplate(dir, slug, &v)
	if err != nil {
		return nil, err
	}
	if t.Category != "" && !slices.ContainsFunc(c.categories, func(tc deploykit.TemplateCategory) bool { return tc.ID == t.Category }) {
		v.Add("category", deploykit.FieldInvalid, "Choose a category from catalog.yaml.")
	}
	v.Merge(t.Validate())
	if err := v.Err(); err != nil {
		return nil, err
	}
	return t, nil
}
