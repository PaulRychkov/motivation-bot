package portion

type EstimateHistory struct {
	confirmed map[string]LastPortion
	seen      map[string]LastPortion
}

func NewEstimateHistory(newestFirst []*Estimate) *EstimateHistory {
	h := &EstimateHistory{confirmed: map[string]LastPortion{}, seen: map[string]LastPortion{}}
	for _, est := range newestFirst {
		for _, it := range est.Items {
			if it.Dish == "" || it.Grams.Mid <= 0 {
				continue
			}
			last := LastPortion{Grams: it.Grams.Mid / it.portionScale(), Per100: it.Per100.Clone(), Measured: it.Evidence.Stated()}
			if it.Pieces > 0 {
				last.Piece = it.Grams.Mid / it.Pieces
			}
			if _, ok := h.seen[it.Dish]; !ok {
				h.seen[it.Dish] = last
			}
			if _, ok := h.confirmed[it.Dish]; !ok && (last.Measured || est.Judged(it.Name)) {
				h.confirmed[it.Dish] = last
			}
		}
	}
	return h
}

func (h *EstimateHistory) Last(dish string, same bool) (LastPortion, bool) {
	if same {
		if last, ok := h.seen[dish]; ok {
			return last, true
		}
	}
	last, ok := h.confirmed[dish]
	return last, ok
}
