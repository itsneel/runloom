package engine

import "github.com/itsneel/runloom/workflows/internal/model"

func (t *executionTrace) reviewProgress() ([]model.ReviewNode, int) {
	nodes := make([]model.ReviewNode, 0, len(t.Nodes))
	for _, n := range t.Nodes {
		nodes = append(
			nodes,
			model.ReviewNode{
				Sequence:   n.Sequence,
				Parent:     n.Parent,
				StepID:     n.StepID,
				Name:       n.Name,
				Type:       n.Type,
				Status:     n.Status,
				StartedAt:  n.StartedAt,
				FinishedAt: n.FinishedAt,
			},
		)
	}
	return nodes, t.Omitted
}
