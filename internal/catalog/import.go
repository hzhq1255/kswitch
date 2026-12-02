package catalog

type ImportAction uint8

const (
	ImportAdd ImportAction = iota
	ImportSkip
	ImportRefresh
	ImportUnchanged
)

type ImportReason uint8

const (
	ImportNew ImportReason = iota
	ImportIdentical
	ImportSameBatch
	ImportSameServerInBatch
	ImportKeepMetadata
	ImportRequiresRefresh
)

// ImportCandidate 只包含判断新增、跳过或刷新所需的目录信息，不包含凭据。
type ImportCandidate struct {
	Source                  Source
	Context, Digest, Server string
}

type ImportDecision struct {
	Action             ImportAction
	Reason             ImportReason
	ID, PreviousDigest string
}

// PlanImport 判定整批导入的操作。按 ID 顺序传入现有条目，使预览和提交对多条匹配的处理一致。
func PlanImport(items []ImportCandidate, entries []Entry, refresh bool) []ImportDecision {
	result := make([]ImportDecision, len(items))
	for i, item := range items {
		result[i] = planEntry(item, entries, refresh)
		if result[i].Action != ImportAdd {
			continue
		}
		for j, previous := range items[:i] {
			if previous.Digest == item.Digest && (result[j].Action == ImportAdd || result[j].Action == ImportRefresh) {
				result[i] = ImportDecision{Action: ImportSkip, Reason: ImportSameBatch}
				break
			}
			if previous.Server == item.Server {
				result[i].Reason = ImportSameServerInBatch
			}
		}
	}
	return result
}

func planEntry(item ImportCandidate, entries []Entry, refresh bool) ImportDecision {
	decision := ImportDecision{Action: ImportAdd, Reason: ImportNew}
	for _, entry := range entries {
		if entry.Source == item.Source && entry.Context == item.Context {
			match := ImportDecision{ID: entry.ID, PreviousDigest: entry.Digest}
			switch {
			case refresh:
				match.Action, match.Reason = ImportRefresh, ImportKeepMetadata
			case entry.Digest == item.Digest:
				match.Action, match.Reason = ImportSkip, ImportIdentical
			default:
				match.Action, match.Reason = ImportUnchanged, ImportRequiresRefresh
			}
			return match
		}
		if entry.Digest == item.Digest {
			decision = ImportDecision{Action: ImportSkip, Reason: ImportIdentical, ID: entry.ID, PreviousDigest: entry.Digest}
		}
	}
	return decision
}
