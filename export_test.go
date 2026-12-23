package deploykit

// PluralCases returns the keys of each plural placeholder's cases in p,
// in the order written.
func PluralCases(p *TextPattern) map[string][]string {
	cases := map[string][]string{}
	for _, part := range p.parts {
		for _, c := range part.cases {
			cases[part.name] = append(cases[part.name], c.key)
		}
	}
	return cases
}
