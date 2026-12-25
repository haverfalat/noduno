package ui

type Selection struct {
	Keys   map[string]bool
	Anchor string
}

func (s *Selection) Apply(keys []string, key string, toggle, extend bool) {
	if s.Keys == nil {
		s.Keys = map[string]bool{}
	}
	if extend && s.Anchor != "" {
		first, last := -1, -1
		for i, k := range keys {
			if k == s.Anchor {
				first = i
			}
			if k == key {
				last = i
			}
		}
		if first >= 0 && last >= 0 {
			if !toggle {
				s.Keys = map[string]bool{}
			}
			if first > last {
				first, last = last, first
			}
			for _, k := range keys[first : last+1] {
				s.Keys[k] = true
			}
			return
		}
	}
	if !toggle {
		s.Keys = map[string]bool{}
	}
	if toggle && s.Keys[key] {
		delete(s.Keys, key)
	} else {
		s.Keys[key] = true
	}
	s.Anchor = key
}
func (s *Selection) Retain(keys []string) {
	valid := map[string]bool{}
	for _, key := range keys {
		if s.Keys[key] {
			valid[key] = true
		}
	}
	s.Keys = valid
}
func (s *Selection) Selected(keys []string) []string {
	var result []string
	for _, key := range keys {
		if s.Keys[key] {
			result = append(result, key)
		}
	}
	return result
}
