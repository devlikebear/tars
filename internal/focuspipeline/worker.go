package focuspipeline

// Workers (bots-4 design §1, decision "만든 봇"): the bot whose conversation a
// stage's turn goes to. A stage's own turns go to its bot. Fixes go to the
// bot that built the work: the latest earlier build stage that was not
// skipped, or, when there is none, the reviewing stage's own bot. Requests
// for changes at the PR and merge gates stay with those stages' bots.

// WorkerFor is the bot the turn p owes now goes to; "" for a pipeline
// without bots. It is pure: the turn's owner saves it (Pipeline.Worker,
// BlockedFact.Worker) when the turn becomes owed, and routing reads that.
func WorkerFor(p Pipeline) string {
	if !p.hasBots() {
		return ""
	}
	i := p.stageIndex(p.Current)
	if i < 0 {
		return ""
	}
	fixing := false
	switch p.Stages[i].KindOf() {
	case StageReview:
		fixing = p.Review.Fixing
	case StagePRReview:
		fixing = p.PRWait == PRWaitFix
	}
	if fixing {
		for j := i - 1; j >= 0; j-- {
			if s := p.Stages[j]; s.KindOf() == StageBuild && s.Status != StatusSkipped {
				return s.Bot
			}
		}
	}
	return p.Stages[i].Bot
}

func (p Pipeline) stageIndex(id StageID) int {
	for i, s := range p.Stages {
		if s.ID == id {
			return i
		}
	}
	return -1
}
