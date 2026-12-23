package catalog

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"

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
	categories []string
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
		c.categories = append(c.categories, id)
	}
	return c, nil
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
	if t.Category != "" && !slices.Contains(c.categories, t.Category) {
		v.Add("category", deploykit.FieldInvalid, "Choose a category from catalog.yaml.")
	}
	v.Merge(t.Validate())
	if err := v.Err(); err != nil {
		return nil, err
	}
	return t, nil
}
