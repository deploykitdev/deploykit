package catalog

import "net/http"

func (s *CatalogService) SetTransport(rt http.RoundTripper) { s.client.Transport = rt }
