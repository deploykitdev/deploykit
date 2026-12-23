package deploykit

import "context"

type CatalogService interface {
	FindCatalog(ctx context.Context) (*Catalog, error)
}

type Catalog struct {
	Categories []TemplateCategory
	Templates  []*Template
}

type TemplateCategory struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func (c *Catalog) FindTemplate(slug string) (*Template, error) {
	for _, t := range c.Templates {
		if t.Slug == slug {
			return t, nil
		}
	}
	return nil, Errorf(ENOTFOUND, "The catalog has no app with this name.")
}

func (c *Catalog) CategoryTitle(id string) string {
	for _, category := range c.Categories {
		if category.ID == id {
			return category.Title
		}
	}
	return ""
}
