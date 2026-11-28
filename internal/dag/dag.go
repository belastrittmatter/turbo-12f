package dag

func Order(deps [][]int) (order []int, cyclic []int) {
	done := make([]bool, len(deps))
	for len(order) < len(deps) {
		progressed := false
		for i := range deps {
			if done[i] {
				continue
			}
			ready := true
			for _, j := range deps[i] {
				if !done[j] {
					ready = false
					break
				}
			}
			if ready {
				done[i], progressed = true, true
				order = append(order, i)
			}
		}
		if !progressed {
			for i := range deps {
				if !done[i] {
					cyclic = append(cyclic, i)
				}
			}
			return nil, cyclic
		}
	}
	return order, nil
}

func Reaches(deps [][]int, from, target int) bool {
	if from < 0 || from >= len(deps) {
		return false
	}
	seen := make([]bool, len(deps))
	stack := []int{from}
	seen[from] = true
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, next := range deps[cur] {
			if next == target {
				return true
			}
			if !seen[next] {
				seen[next] = true
				stack = append(stack, next)
			}
		}
	}
	return false
}
