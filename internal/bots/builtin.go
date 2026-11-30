package bots

// CheckerID is the bot that stands for the verify commands. It is a script's
// exit code, not a model, so it is listed but can never be given a stage.
const CheckerID = "checker"

// Builtins are the team a pipeline already has. They only name what its
// stages do today, so they set no tier, instructions, lists or ceiling. They
// come from code: no file can add to, replace or remove one.
func Builtins() []Record {
	return []Record{
		{ID: "leader", Name: "Leader", Role: "Hears the idea and writes the plan"},
		{ID: "maker", Name: "Maker", Role: "Builds to the plan"},
		{ID: "reviewer", Name: "Reviewer", Role: "Looks for problems in what was made"},
		{ID: CheckerID, Name: "Checker", Role: "Runs the checks and reports pass or fail"},
	}
}

func builtin(id string) (Record, bool) {
	for _, r := range Builtins() {
		if r.ID == id {
			return r, true
		}
	}
	return Record{}, false
}

// IsBuiltin reports whether id belongs to a built-in bot.
func IsBuiltin(id string) bool {
	_, ok := builtin(id)
	return ok
}
