package main

// selection stores stable row identities independently of widget recycling.
type selection struct {
	keys   map[string]bool
	anchor string
}

func (s *selection) apply(keys []string, key string, toggle, extend bool) {
	if s.keys == nil {
		s.keys = map[string]bool{}
	}
	if extend && s.anchor != "" {
		first, last := -1, -1
		for i, k := range keys {
			if k == s.anchor {
				first = i
			}
			if k == key {
				last = i
			}
		}
		if first >= 0 && last >= 0 {
			if !toggle {
				s.keys = map[string]bool{}
			}
			if first > last {
				first, last = last, first
			}
			for _, k := range keys[first : last+1] {
				s.keys[k] = true
			}
			return
		}
	}
	if !toggle {
		s.keys = map[string]bool{}
	}
	if toggle && s.keys[key] {
		delete(s.keys, key)
	} else {
		s.keys[key] = true
	}
	s.anchor = key
}
func (s *selection) retain(keys []string) {
	valid := map[string]bool{}
	for _, key := range keys {
		if s.keys[key] {
			valid[key] = true
		}
	}
	s.keys = valid
}
func (s *selection) selected(keys []string) []string {
	var result []string
	for _, key := range keys {
		if s.keys[key] {
			result = append(result, key)
		}
	}
	return result
}
