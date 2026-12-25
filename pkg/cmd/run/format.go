package run

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/avivsinai/jenkins-cli/pkg/cmd/shared"
)

type runListOutput struct {
	SchemaVersion string         `json:"schemaVersion"`
	Items         []runListItem  `json:"items"`
	Groups        []runListGroup `json:"groups,omitempty"`
	NextCursor    string         `json:"nextCursor,omitempty"`
	// ScanStoppedAfter is the number of builds searched when the scan bound
	// ended the search before its result was complete.
	ScanStoppedAfter int              `json:"scanStoppedAfter,omitempty"`
	Metadata         *runListMetadata `json:"metadata,omitempty"`
}

type runSearchOutput struct {
	SchemaVersion string          `json:"schemaVersion"`
	Items         []runSearchItem `json:"items"`
	// ScanStoppedAfter is the per-job --max-scan bound when it left older builds
	// unsearched that could belong in Items.
	ScanStoppedAfter int                `json:"scanStoppedAfter,omitempty"`
	Metadata         *runSearchMetadata `json:"metadata,omitempty"`
}

type runListItem struct {
	ID         string         `json:"id"`
	Number     int64          `json:"number"`
	Status     string         `json:"status"`
	Result     string         `json:"result,omitempty"`
	DurationMs int64          `json:"durationMs"`
	StartTime  string         `json:"startTime,omitempty"`
	Branch     string         `json:"branch,omitempty"`
	Commit     string         `json:"commit,omitempty"`
	URL        string         `json:"url,omitempty"`
	QueueID    int64          `json:"queueId,omitempty"`
	Fields     map[string]any `json:"fields,omitempty"`
}

type runSearchItem struct {
	JobPath    string         `json:"jobPath"`
	ID         string         `json:"id"`
	Number     int64          `json:"number"`
	Status     string         `json:"status"`
	Result     string         `json:"result,omitempty"`
	DurationMs int64          `json:"durationMs"`
	StartTime  string         `json:"startTime,omitempty"`
	Branch     string         `json:"branch,omitempty"`
	Commit     string         `json:"commit,omitempty"`
	URL        string         `json:"url,omitempty"`
	QueueID    int64          `json:"queueId,omitempty"`
	Fields     map[string]any `json:"fields,omitempty"`
}

type runListGroup struct {
	Key   string       `json:"key"`
	Value string       `json:"value"`
	Count int          `json:"count,omitempty"`
	First *runListItem `json:"first,omitempty"`
	Last  *runListItem `json:"last,omitempty"`
}

type runListMetadata struct {
	Filters     *filterMetadata    `json:"filters,omitempty"`
	Parameters  []runParameterInfo `json:"parameters,omitempty"`
	Suggestions []string           `json:"suggestions,omitempty"`
	Fields      []string           `json:"fields,omitempty"`
	Selection   []string           `json:"selection,omitempty"`
	Since       string             `json:"since,omitempty"`
	GroupBy     string             `json:"groupBy,omitempty"`
	Aggregation string             `json:"aggregation,omitempty"`
}

type runSearchMetadata struct {
	Folder      string   `json:"folder,omitempty"`
	JobGlob     string   `json:"jobGlob,omitempty"`
	Filters     []string `json:"filters,omitempty"`
	Since       string   `json:"since,omitempty"`
	JobsScanned int      `json:"jobsScanned,omitempty"`
	MaxScan     int      `json:"maxScan,omitempty"`
	Selection   []string `json:"selection,omitempty"`
}

type filterMetadata struct {
	Available []string `json:"available,omitempty"`
	Operators []string `json:"operators,omitempty"`
}

type runParameterInfo struct {
	Name         string   `json:"name"`
	Type         string   `json:"type,omitempty"`
	InputFlag    string   `json:"inputFlag,omitempty"`
	Default      string   `json:"default,omitempty"`
	IsSecret     bool     `json:"isSecret"`
	SampleValues []string `json:"sampleValues,omitempty"`
	Frequency    float64  `json:"frequency,omitempty"`
}

type runParamsOutput struct {
	JobPath    string             `json:"jobPath"`
	Source     string             `json:"source"`
	Parameters []runParameterInfo `json:"parameters"`
}

type runTriggerOutput struct {
	JobPath       string `json:"jobPath"`
	Message       string `json:"message"`
	QueueLocation string `json:"queueLocation,omitempty"`
}

type runDetailOutput struct {
	ID                  string          `json:"id"`
	Number              int64           `json:"number"`
	JobPath             string          `json:"jobPath"`
	URL                 string          `json:"url"`
	Status              string          `json:"status"`
	Result              string          `json:"result,omitempty"`
	StartTime           string          `json:"startTime,omitempty"`
	DurationMs          int64           `json:"durationMs"`
	EstimatedDurationMs int64           `json:"estimatedDurationMs,omitempty"`
	Parameters          []runParameter  `json:"parameters,omitempty"`
	SCM                 *runSCMInfo     `json:"scm,omitempty"`
	Causes              []runCause      `json:"causes,omitempty"`
	Stages              []runStage      `json:"stages,omitempty"`
	Artifacts           []artifactItem  `json:"artifacts,omitempty"`
	Tests               *runTestSummary `json:"tests,omitempty"`
	Queue               *runQueueInfo   `json:"queue,omitempty"`
	Node                *runNodeInfo    `json:"node,omitempty"`
	Description         string          `json:"description,omitempty"`
	DisplayName         string          `json:"displayName,omitempty"`
}

type runParameter struct {
	Name  string `json:"name"`
	Value any    `json:"value"`
}

type runSCMInfo struct {
	Branch string `json:"branch,omitempty"`
	Commit string `json:"commit,omitempty"`
	Repo   string `json:"repo,omitempty"`
	Author string `json:"author,omitempty"`
}

type runCause struct {
	Type        string `json:"type,omitempty"`
	UserID      string `json:"userId,omitempty"`
	UserName    string `json:"userName,omitempty"`
	Description string `json:"description,omitempty"`
}

type runStage struct {
	Name            string `json:"name"`
	Status          string `json:"status,omitempty"`
	Result          string `json:"result,omitempty"`
	DurationMs      int64  `json:"durationMs"`
	StartTime       string `json:"startTime,omitempty"`
	PauseDurationMs int64  `json:"pauseDurationMs,omitempty"`
}

type runTestSummary struct {
	Total   int `json:"total"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
	// Failure details support the human summary without changing run JSON.
	failedCases     []shared.TestCase
	failedCaseCount int
}

type runQueueInfo struct {
	ID       int64  `json:"id"`
	QueuedAt string `json:"queuedAt,omitempty"`
}

type runNodeInfo struct {
	DisplayName string `json:"displayName,omitempty"`
	Executor    int    `json:"executor,omitempty"`
}

type runCursorPayload struct {
	JobPath string `json:"jobPath,omitempty"`
	Number  int64  `json:"number"`
}

func assembleRunListOutput(jobPath string, opts runListOptions, runs []*runInspection, groups map[string]*runGroupAccumulator, collector *metadataCollector, nextCursor string) runListOutput {
	normalized := normalizeJobPath(jobPath)
	items := make([]runListItem, 0, len(runs))
	for _, run := range runs {
		if run == nil {
			continue
		}
		items = append(items, buildRunListItem(normalized, run, opts))
	}

	groupItems := make([]runListGroup, 0, len(groups))
	if len(groups) > 0 {
		for value, acc := range groups {
			group := runListGroup{
				Key:   opts.GroupBy,
				Value: value,
				Count: acc.Count,
			}
			if acc.First != nil {
				first := buildRunListItem(normalized, acc.First, opts)
				group.First = &first
			}
			if acc.Last != nil {
				last := buildRunListItem(normalized, acc.Last, opts)
				group.Last = &last
			}
			groupItems = append(groupItems, group)
		}
		sort.Slice(groupItems, func(i, j int) bool {
			if groupItems[i].Count == groupItems[j].Count {
				return strings.ToLower(groupItems[i].Value) < strings.ToLower(groupItems[j].Value)
			}
			return groupItems[i].Count > groupItems[j].Count
		})
	}

	output := runListOutput{
		SchemaVersion: "1.0",
		Items:         items,
		Groups:        groupItems,
		NextCursor:    nextCursor,
	}
	if opts.WithMeta && collector != nil {
		output.Metadata = collector.metadata(jobPath, opts)
	}
	return output
}

func buildRunSearchItem(jobPath string, item runListItem) runSearchItem {
	result := runSearchItem{
		JobPath:    normalizeJobPath(jobPath),
		ID:         item.ID,
		Number:     item.Number,
		Status:     item.Status,
		Result:     item.Result,
		DurationMs: item.DurationMs,
		StartTime:  item.StartTime,
		Branch:     item.Branch,
		Commit:     item.Commit,
		URL:        item.URL,
		QueueID:    item.QueueID,
	}
	if len(item.Fields) > 0 {
		fields := make(map[string]any, len(item.Fields))
		for k, v := range item.Fields {
			fields[k] = v
		}
		result.Fields = fields
	}
	return result
}

func buildRunListItem(jobPath string, inspection *runInspection, opts runListOptions) runListItem {
	summary := inspection.Summary
	status := statusFromFlags(summary.Building)
	result := resultForList(summary.Result, summary.Building)
	scm := extractSCMInfo(jobPath, summary.Actions, summary.ChangeSet)

	item := runListItem{
		ID:         fmt.Sprintf("%s/%d", jobPath, summary.Number),
		Number:     summary.Number,
		Status:     status,
		Result:     result,
		DurationMs: summary.Duration,
		StartTime:  formatTimestamp(summary.Timestamp),
	}

	if scm != nil {
		item.Branch = scm.Branch
		item.Commit = scm.Commit
	}
	if summary.URL != "" {
		item.URL = summary.URL
	}
	if summary.QueueID > 0 {
		item.QueueID = summary.QueueID
	}

	if len(opts.SelectFields) > 0 {
		fields := make(map[string]any, len(opts.SelectFields))
		for _, field := range opts.SelectFields {
			switch field {
			case "number":
				fields["number"] = item.Number
			case "status":
				fields["status"] = item.Status
			case "result":
				fields["result"] = item.Result
			case "starttime":
				fields["startTime"] = item.StartTime
			case "durationms":
				fields["durationMs"] = item.DurationMs
			case "branch":
				fields["branch"] = item.Branch
			case "commit":
				fields["commit"] = item.Commit
			case "url":
				fields["url"] = summary.URL
			case "queueid":
				if summary.QueueID > 0 {
					fields["queueId"] = summary.QueueID
				}
			case "parameters":
				if len(inspection.Parameters) > 0 {
					copyParams := make(map[string]string, len(inspection.Parameters))
					for k, v := range inspection.Parameters {
						copyParams[k] = v
					}
					fields["parameters"] = copyParams
				}
			case "artifacts":
				if len(inspection.Artifacts) > 0 {
					fields["artifacts"] = inspection.Artifacts
				}
			case "causes":
				if len(inspection.Causes) > 0 {
					fields["causes"] = inspection.Causes
				}
			case "estimateddurationms":
				if summary.EstimatedDuration > 0 {
					fields["estimatedDurationMs"] = summary.EstimatedDuration
				}
			}
		}
		if len(fields) > 0 {
			item.Fields = fields
		}
	}

	return item
}

func buildRunDetailOutput(jobPath string, detail runDetail, testReport *shared.TestReport) runDetailOutput {
	normalized := normalizeJobPath(jobPath)
	status := statusFromFlags(detail.Building)
	result := ""
	if !detail.Building {
		result = shared.FinalResult(detail.Result)
	}

	parameters := extractParameters(detail)
	scm := extractSCMInfo(normalized, detail.Actions, detail.ChangeSet)
	causes := extractCauses(detail.Actions)
	stages := extractStages(detail.Stages)
	tests := extractTestSummary(testReport)

	var queueInfo *runQueueInfo
	if detail.QueueID > 0 {
		queueInfo = &runQueueInfo{ID: detail.QueueID}
	}

	var nodeInfo *runNodeInfo
	if detail.BuiltOn != "" || (detail.Executor != nil && detail.Executor.Number > 0) {
		nodeInfo = &runNodeInfo{DisplayName: detail.BuiltOn}
		if detail.Executor != nil {
			nodeInfo.Executor = detail.Executor.Number
		}
	}

	output := runDetailOutput{
		ID:                  fmt.Sprintf("%s/%d", normalized, detail.Number),
		Number:              detail.Number,
		JobPath:             normalized,
		URL:                 detail.URL,
		Status:              status,
		Result:              result,
		StartTime:           formatTimestamp(detail.Timestamp),
		DurationMs:          detail.Duration,
		EstimatedDurationMs: detail.EstimatedDuration,
		Parameters:          parameters,
		SCM:                 scm,
		Causes:              causes,
		Stages:              stages,
		Artifacts:           detail.Artifacts,
		Tests:               tests,
		Queue:               queueInfo,
		Node:                nodeInfo,
		Description:         strings.TrimSpace(detail.Description),
		DisplayName:         strings.TrimSpace(detail.FullDisplayName),
	}

	return output
}

func collectRerunParameters(detail runDetail) (url.Values, error) {
	params := extractParameters(detail)
	out := make(url.Values, len(params))
	for _, param := range params {
		if param.Value == nil {
			continue
		}
		switch value := param.Value.(type) {
		case []any:
			for _, item := range value {
				out.Add(param.Name, fmt.Sprint(item))
			}
		case []string:
			for _, item := range value {
				out.Add(param.Name, item)
			}
		case map[string]any:
			return nil, fmt.Errorf("rerun parameter %q has unsupported object value", param.Name)
		default:
			out.Set(param.Name, fmt.Sprint(value))
		}
	}
	return out, nil
}

func extractParameters(detail runDetail) []runParameter {
	var params []runParameter
	seen := make(map[string]struct{})

	appendParam := func(name string, value any) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		if _, exists := seen[name]; exists {
			return
		}
		params = append(params, runParameter{Name: name, Value: normalizeParameterValue(value)})
		seen[name] = struct{}{}
	}

	for _, entry := range detail.Parameters {
		name, _ := entry["name"].(string)
		value := entry["value"]
		appendParam(name, value)
	}

	for _, action := range detail.Actions {
		rawParams, ok := action["parameters"].([]any)
		if !ok {
			continue
		}
		for _, raw := range rawParams {
			if paramMap, ok := raw.(map[string]any); ok {
				name, _ := paramMap["name"].(string)
				appendParam(name, paramMap["value"])
			}
		}
	}

	sort.Slice(params, func(i, j int) bool {
		return params[i].Name < params[j].Name
	})
	return params
}

func normalizeParameterValue(value any) any {
	switch v := value.(type) {
	case nil:
		return nil
	case string:
		return v
	case bool:
		return v
	case int:
		return int64(v)
	case int32:
		return int64(v)
	case int64:
		return v
	case float32:
		f := float64(v)
		if f == math.Trunc(f) {
			return int64(f)
		}
		return f
	case float64:
		if v == math.Trunc(v) {
			return int64(v)
		}
		return v
	case []any:
		values := make([]any, len(v))
		for i, item := range v {
			values[i] = normalizeParameterValue(item)
		}
		return values
	case []string:
		return v
	default:
		return fmt.Sprint(value)
	}
}

// displayParameterValue formats a parameter value for human-readable output.
// nil values are rendered as an empty string instead of "<nil>".
func displayParameterValue(value any) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

// scmRevisionHash returns the revision recorded by SCMRevisionAction, which
// multibranch and other SCM API jobs attach for the job's own source. Branch
// and tag revisions carry "hash"; pull request revisions carry "pullHash".
func scmRevisionHash(actions []map[string]any) string {
	for _, action := range actions {
		if action["_class"] != "jenkins.scm.api.SCMRevisionAction" {
			continue
		}
		if revision, ok := action["revision"].(map[string]any); ok {
			for _, key := range []string{"hash", "pullHash"} {
				if hash, ok := revision[key].(string); ok && hash != "" {
					return hash
				}
			}
		}
	}
	return ""
}

// sourceBuildData selects the git BuildData for the job's own source. Pipeline
// libraries loaded from Git add BuildData actions too, often before the source
// checkout, so prefer an exact current checkout match across all actions before
// considering a marked PR head. Branch names alone cannot identify a repository.
func sourceBuildData(actions []map[string]any, revision string) map[string]any {
	if revision == "" {
		return nil
	}
	for _, action := range actions {
		lastBuilt, _ := action["lastBuiltRevision"].(map[string]any)
		if sha, _ := lastBuilt["SHA1"].(string); sha == revision {
			return action
		}
	}
	for _, action := range actions {
		if buildDataHasRevision(action, revision) {
			return action
		}
	}
	return nil
}

// buildDataHasRevision reports whether a BuildData action built revision.
// Pull requests built with the merge strategy record a local merge commit as
// lastBuiltRevision; the pull request head is the build's marked revision in
// buildsByBranchName.
func buildDataHasRevision(action map[string]any, revision string) bool {
	lastBuilt, _ := action["lastBuiltRevision"].(map[string]any)
	current, _ := lastBuilt["SHA1"].(string)
	if current == "" {
		return false
	}
	builds, _ := action["buildsByBranchName"].(map[string]any)
	for _, raw := range builds {
		build, _ := raw.(map[string]any)
		built, _ := build["revision"].(map[string]any)
		marked, _ := build["marked"].(map[string]any)
		// buildsByBranchName retains historical branches. Only a marked
		// revision associated with this action's current checkout applies.
		if built["SHA1"] == current && marked["SHA1"] == revision {
			return true
		}
	}
	return false
}

func extractSCMInfo(_ string, actions []map[string]any, change changeSet) *runSCMInfo {
	info := &runSCMInfo{}

	revision := scmRevisionHash(actions)
	info.Commit = revision
	if revision != "" {
		// Any other git checkout (a Pipeline library) describes another
		// repository, so only the one that built the revision applies.
		source := sourceBuildData(actions, revision)
		actions = nil
		if source != nil {
			actions = []map[string]any{source}
		}
	}

	for _, action := range actions {
		if lastBuilt, ok := action["lastBuiltRevision"].(map[string]any); ok {
			if sha, ok := lastBuilt["SHA1"].(string); ok && info.Commit == "" {
				info.Commit = sha
			}
			if branches, ok := lastBuilt["branch"].([]any); ok {
				for _, branchAny := range branches {
					if bMap, ok := branchAny.(map[string]any); ok {
						if name, ok := bMap["name"].(string); ok && info.Branch == "" {
							info.Branch = name
						}
					}
				}
			}
		}

		if branchMap, ok := action["buildsByBranchName"].(map[string]any); ok {
			for name, raw := range branchMap {
				if info.Branch == "" {
					info.Branch = name
				}
				if entry, ok := raw.(map[string]any); ok {
					if rev, ok := entry["revision"].(string); ok && info.Commit == "" {
						info.Commit = rev
					}
				}
			}
		}

		if remotes, ok := action["remoteUrls"].([]any); ok {
			for _, remote := range remotes {
				if s, ok := remote.(string); ok && info.Repo == "" {
					info.Repo = s
					break
				}
			}
		}

		if remote, ok := action["remoteUrl"].(string); ok && info.Repo == "" {
			info.Repo = remote
		}
	}

	for _, item := range change.Items {
		if info.Commit == "" && item.CommitID != "" {
			info.Commit = item.CommitID
		}
		if info.Author == "" {
			switch {
			case item.AuthorEmail != "":
				info.Author = item.AuthorEmail
			case item.Author.FullName != "":
				info.Author = item.Author.FullName
			}
		}
		if info.Commit != "" && info.Author != "" {
			break
		}
	}

	if info.Branch == "" && info.Commit == "" && info.Repo == "" && info.Author == "" {
		return nil
	}

	return info
}

func extractCauses(actions []map[string]any) []runCause {
	var causes []runCause
	seen := make(map[string]struct{})

	for _, action := range actions {
		rawCauses, ok := action["causes"].([]any)
		if !ok {
			continue
		}
		for _, raw := range rawCauses {
			causeMap, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			description := getString(causeMap["shortDescription"])
			className := getString(causeMap["_class"])
			cause := runCause{
				Type:        classifyCause(className, description),
				UserID:      getString(causeMap["userId"]),
				UserName:    getString(causeMap["userName"]),
				Description: description,
			}
			key := fmt.Sprintf("%s|%s|%s|%s", cause.Type, cause.UserID, cause.UserName, cause.Description)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			causes = append(causes, cause)
		}
	}

	return causes
}

func extractStages(rawStages []map[string]any) []runStage {
	if len(rawStages) == 0 {
		return nil
	}

	stages := make([]runStage, 0, len(rawStages))
	for _, raw := range rawStages {
		name := getString(raw["name"])
		if name == "" {
			continue
		}

		stage := runStage{
			Name:            name,
			Status:          strings.ToLower(getString(raw["status"])),
			Result:          strings.ToUpper(getString(raw["result"])),
			DurationMs:      toInt64(raw["durationMillis"], raw["durationMs"], raw["duration"]),
			PauseDurationMs: toInt64(raw["pauseDurationMillis"], raw["pauseDurationMs"]),
			StartTime:       formatTimestampAny(raw["startTimeMillis"], raw["startTime"]),
		}

		if stage.Status == "" && stage.Result != "" {
			stage.Status = statusFromResult(stage.Result)
		}

		stages = append(stages, stage)
	}

	return stages
}

func extractTestSummary(report *shared.TestReport) *runTestSummary {
	if report == nil {
		return nil
	}
	summary := &runTestSummary{
		Total:   report.TotalCount,
		Failed:  report.FailCount,
		Skipped: report.SkipCount,
	}
	for _, suite := range report.Suites {
		for _, c := range suite.Cases {
			if c.Failed() {
				summary.failedCaseCount++
				if len(summary.failedCases) < maxSummaryFailures {
					summary.failedCases = append(summary.failedCases, c)
				}
			}
		}
	}
	return summary
}

func statusFromFlags(building bool) string {
	if building {
		return "running"
	}
	return "completed"
}

func resultForList(result string, building bool) string {
	if building {
		return ""
	}
	result = strings.ToUpper(strings.TrimSpace(result))
	if result == "" {
		return "SUCCESS"
	}
	return result
}

func statusFromResult(result string) string {
	switch strings.ToUpper(result) {
	case "SUCCESS", "UNSTABLE", "FAILURE", "ABORTED", "NOT_BUILT":
		return "completed"
	default:
		return ""
	}
}

func formatTimestamp(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.UnixMilli(ts).UTC().Format(time.RFC3339)
}

func formatTimestampAny(values ...any) string {
	for _, v := range values {
		switch typed := v.(type) {
		case int64:
			if typed > 0 {
				return formatTimestamp(typed)
			}
		case int:
			if typed > 0 {
				return formatTimestamp(int64(typed))
			}
		case float64:
			if typed > 0 {
				return formatTimestamp(int64(typed))
			}
		case string:
			if strings.TrimSpace(typed) != "" {
				return typed
			}
		}
	}
	return ""
}

func getString(value any) string {
	if value == nil {
		return ""
	}
	if s, ok := value.(string); ok {
		return s
	}
	return fmt.Sprint(value)
}

func classifyCause(className, description string) string {
	className = strings.ToLower(className)
	switch {
	case strings.Contains(className, "useridcause"):
		return "user"
	case strings.Contains(className, "scmtrigger"):
		return "scm"
	case strings.Contains(className, "timertrigger"):
		return "timer"
	case strings.Contains(className, "upstream"):
		return "upstream"
	}

	desc := strings.ToLower(description)
	switch {
	case strings.Contains(desc, "user"):
		return "user"
	case strings.Contains(desc, "scm"):
		return "scm"
	case strings.Contains(desc, "timer"):
		return "timer"
	case strings.Contains(desc, "upstream"):
		return "upstream"
	default:
		return "other"
	}
}

func toInt64(values ...any) int64 {
	for _, value := range values {
		switch v := value.(type) {
		case int64:
			if v != 0 {
				return v
			}
		case int:
			if v != 0 {
				return int64(v)
			}
		case float64:
			if v != 0 {
				return int64(v)
			}
		case float32:
			if v != 0 {
				return int64(v)
			}
		}
	}
	return 0
}

func normalizeJobPath(jobPath string) string {
	return strings.Trim(strings.TrimSpace(jobPath), "/")
}

func encodeRunCursor(jobPath string, number int64) string {
	payload := runCursorPayload{
		JobPath: jobPath,
		Number:  number,
	}
	bytes, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(bytes)
}

func decodeRunCursor(cursor string) (runCursorPayload, error) {
	var payload runCursorPayload
	if cursor == "" {
		return payload, nil
	}
	bytes, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return payload, fmt.Errorf("decode cursor: %w", err)
	}
	if err := json.Unmarshal(bytes, &payload); err != nil {
		return payload, fmt.Errorf("decode cursor: %w", err)
	}
	return payload, nil
}
