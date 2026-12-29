package tracker

import (
	"github.com/zweiundeins/lith/events"
	"github.com/zweiundeins/lith/writer"
)

// MaxRankLength is the longest rank a move gives. Moves between the same
// two neighbours lengthen the fraction, about a character every six
// moves; past this length the project's ranks are renumbered first.
const MaxRankLength = 64

// Reranked gives an issue a new rank in the same place of its project's
// order, when the project's ranks are renumbered; nobody moved it.
type Reranked struct {
	From string `json:"from"`
	Rank string `json:"rank"`
}

func (Reranked) issueEvent() {}

var RerankedType = defineIssue[Reranked]("issue.reranked")

var rerankDecider = issueDecider(func(rank string, s IssueState) ([]IssueEvent, error) {
	if !s.Exists || s.Rank == rank {
		return nil, nil
	}
	return []IssueEvent{Reranked{From: s.Rank, Rank: rank}}, nil
})

// rankRoom reports whether a move between lower and upper gets a rank of
// at most MaxRankLength.
func rankRoom(lower, upper string) bool {
	r, err := RankBetween(lower, upper)
	return err == nil && len(r) <= MaxRankLength
}

// rerank renumbers the ranks of every issue of a project, deleted ones
// included, in their order: short ranks, one apart.
func rerank(tx *writer.Tx, project string, m events.Meta) error {
	ids, err := issueIDs(tx, `SELECT id FROM issues WHERE project_id = ? ORDER BY rank, id`, project)
	if err != nil {
		return err
	}
	rank := ""
	for _, id := range ids {
		if rank, err = RankBetween(rank, ""); err != nil {
			return err
		}
		if err := events.Execute(Store(), tx, rerankDecider, IssueStream.ID(id), events.Any, rank, m); err != nil {
			return err
		}
	}
	return nil
}
