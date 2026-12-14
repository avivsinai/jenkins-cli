package shared_test

import (
	"encoding/json"
	"testing"

	"github.com/avivsinai/jenkins-cli/pkg/cmd/shared"
)

// FuzzTestReportDecode drives TestReport.UnmarshalJSON with arbitrary bytes.
//
// Documented invariants (hold for every input that decodes successfully):
//  1. TotalCount equals PassCount + FailCount + SkipCount, unless an explicit
//     totalCount was present in the payload: an explicit total, including
//     zero, wins and may differ from the sum (unit test
//     TestTestReportCountFallback covers "explicit total" and "explicit zero").
//  2. FailedOnly() keeps the original counts (TotalCount/PassCount/FailCount/
//     SkipCount) and retains only cases whose status is FAILED or REGRESSION.
//
// The decoder must never panic on malformed JSON (resty decodes the Jenkins
// testReport/api/json payload into this struct inside FetchTestReport).
// Inputs are bounded to keep a single execution fast.
func FuzzTestReportDecode(f *testing.F) {
	// Seeds from TestTestReportCountFallback.
	f.Add([]byte(`{"passCount":3,"failCount":2,"skipCount":1}`))
	f.Add([]byte(`{"passCount":3}`))
	f.Add([]byte(`{"failCount":2}`))
	f.Add([]byte(`{"skipCount":4}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"totalCount":8,"passCount":3,"failCount":2}`))
	f.Add([]byte(`{"totalCount":0,"passCount":3}`))
	// Seed from TestTestReportFailureFieldsAndFiltering (suite/case fields).
	f.Add([]byte(`{"passCount":1,"failCount":2,"skipCount":1,"suites":[` +
		`{"name":"mixed","cases":[` +
		`{"className":"example.Calculator","name":"test_sum","status":"FAILED","duration":0.1,"errorDetails":"expected 4, got 5","errorStackTrace":"assertion\n  at Calculator:41","failedSince":41,"age":2},` +
		`{"className":"example.Calculator","name":"test_other","status":"REGRESSION"},` +
		`{"name":"fixed","status":"FIXED"}]},` +
		`{"name":"passing","cases":[{"name":"pass","status":"PASSED"},{"name":"skip","status":"SKIPPED"}]}]}`))
	// Seed from the reused-decode case: decoding must not retain prior fields.
	f.Add([]byte(`{"failCount":1}`))

	f.Fuzz(func(t *testing.T, payload []byte) {
		if len(payload) > 64*1024 {
			payload = payload[:64*1024]
		}
		var report shared.TestReport
		if err := json.Unmarshal(payload, &report); err != nil {
			return
		}
		// Detect an explicit totalCount with the default encoding/json behavior.
		var explicit struct {
			TotalCount *int `json:"totalCount"`
		}
		_ = json.Unmarshal(payload, &explicit)
		if explicit.TotalCount == nil &&
			report.TotalCount != report.PassCount+report.FailCount+report.SkipCount {
			t.Fatalf("no explicit total: total %d != pass %d + fail %d + skip %d",
				report.TotalCount, report.PassCount, report.FailCount, report.SkipCount)
		}
		assertCountsFiltered(t, &report)

		// Reuse the same value: the aux-pointer decode path must reset every
		// field, so the invariants hold again after a second decode.
		if err := json.Unmarshal(payload, &report); err != nil {
			return
		}
		if explicit.TotalCount == nil &&
			report.TotalCount != report.PassCount+report.FailCount+report.SkipCount {
			t.Fatalf("after reuse: total %d != pass %d + fail %d + skip %d",
				report.TotalCount, report.PassCount, report.FailCount, report.SkipCount)
		}
		assertCountsFiltered(t, &report)
	})
}

func assertCountsFiltered(t *testing.T, report *shared.TestReport) {
	t.Helper()
	filtered := report.FailedOnly()
	if filtered.TotalCount != report.TotalCount ||
		filtered.PassCount != report.PassCount ||
		filtered.FailCount != report.FailCount ||
		filtered.SkipCount != report.SkipCount {
		t.Fatalf("FailedOnly changed counts: got total %d pass %d fail %d skip %d, want total %d pass %d fail %d skip %d",
			filtered.TotalCount, filtered.PassCount, filtered.FailCount, filtered.SkipCount,
			report.TotalCount, report.PassCount, report.FailCount, report.SkipCount)
	}
	for _, suite := range filtered.Suites {
		for _, c := range suite.Cases {
			if !c.Failed() {
				t.Fatalf("FailedOnly kept non-failing case %q with status %q", c.Name, c.Status)
			}
		}
	}
}
