package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func retentionSettings(mode string, days int, buckets ...string) settings {
	return settings{
		Provider:                providerOVH,
		Buckets:                 buckets,
		Region:                  "UK",
		OVHServiceName:          fakeOVHService,
		OVHUserRole:             defaultOVHUserRole,
		OVHStoragePolicyRole:    defaultOVHStoragePolicyRole,
		Output:                  defaultOutputFormat,
		OVHDefaultRetention:     mode,
		OVHDefaultRetentionDays: days,
	}
}

func addLockedBucket(project *fakeOVHProject, name string, lock *ovhStorageLockConfiguration) {
	owner := project.addUser(name)
	project.addBucket(name, owner, ovhVersioningStatusEnabled)
	project.containers[name].ObjectLock = lock
}

func objectLockWrites(t *testing.T, project *fakeOVHProject) []string {
	t.Helper()
	bodies := make([]string, 0)
	for _, call := range project.writes() {
		encoded, err := json.Marshal(call.Body)
		if err != nil {
			t.Fatalf("marshal recorded body: %v", err)
		}
		if strings.Contains(string(encoded), `"objectLock"`) {
			bodies = append(bodies, call.Method+" "+call.Path+" "+string(encoded))
		}
	}
	return bodies
}

func TestOVHComplianceRetentionNeedsConfirmation(t *testing.T) {
	cfg := retentionSettings(ovhRetentionCompliance, 30, "alpha")
	if err := validateSettings(cfg); err == nil || !strings.Contains(err.Error(), "--ovh-confirm-compliance") {
		t.Fatalf("a real compliance run without confirmation should be refused, got %v", err)
	}

	dryRun := cfg
	dryRun.DryRun = true
	if err := validateSettings(dryRun); err != nil {
		t.Fatalf("a compliance dry run shouldn't need confirmation: %v", err)
	}
	confirmed := cfg
	confirmed.OVHConfirmCompliance = true
	if err := validateSettings(confirmed); err != nil {
		t.Fatalf("a confirmed compliance run should be allowed: %v", err)
	}
	if err := validateSettings(retentionSettings(ovhRetentionGovernance, 1, "alpha")); err != nil {
		t.Fatalf("governance shouldn't need confirmation: %v", err)
	}

	project := newFakeOVHProject(t)
	addLockedBucket(project, "alpha", &ovhStorageLockConfiguration{Status: ovhObjectLockStatusEnabled})
	if _, err := provision(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "--ovh-confirm-compliance") {
		t.Fatalf("the retention step must refuse an unconfirmed compliance run even without validation, got %v", err)
	}
	if writes := project.writes(); len(writes) != 0 {
		t.Fatalf("an unconfirmed compliance run made %v", writes)
	}
}

func TestSetOVHDefaultRetentionComplianceDryRunOnlyReads(t *testing.T) {
	project := newFakeOVHProject(t)
	addLockedBucket(project, "alpha", &ovhStorageLockConfiguration{Status: ovhObjectLockStatusEnabled})

	cfg := retentionSettings(ovhRetentionCompliance, 30, "alpha")
	cfg.DryRun = true
	result, err := provision(context.Background(), cfg)
	if err != nil {
		t.Fatalf("provision returned error: %v", err)
	}
	if writes := project.writes(); len(writes) != 0 {
		t.Fatalf("a dry run must only read, but it made %v", writes)
	}
	if result.Changed == nil || !*result.Changed || len(result.Resources[0].Changes) != 1 {
		t.Fatalf("expected the dry run to plan the compliance retention, got %+v", result)
	}
	if project.containers["alpha"].ObjectLock.Rule != nil {
		t.Fatal("a dry run set a retention rule")
	}
}

func TestSetOVHDefaultRetentionRefusesABucketWithoutObjectLock(t *testing.T) {
	project := newFakeOVHProject(t)
	addLockedBucket(project, "alpha", &ovhStorageLockConfiguration{Status: ovhObjectLockStatusEnabled})
	addLockedBucket(project, "beta", nil)

	_, err := provision(context.Background(), retentionSettings(ovhRetentionGovernance, 1, "alpha", "beta"))
	if err == nil || !strings.Contains(err.Error(), `"beta"`) {
		t.Fatalf("expected beta to be refused for having no Object Lock, got %v", err)
	}
	if writes := project.writes(); len(writes) != 0 {
		t.Fatalf("a refused run must change nothing, but it made %v", writes)
	}
}

func TestSetOVHDefaultRetentionSetsAndRemovesTheRule(t *testing.T) {
	project := newFakeOVHProject(t)
	addLockedBucket(project, "alpha", &ovhStorageLockConfiguration{Status: ovhObjectLockStatusEnabled})
	path := "/cloud/project/" + fakeOVHService + "/region/UK/storage/alpha"

	if _, err := provision(context.Background(), retentionSettings(ovhRetentionGovernance, 1, "alpha")); err != nil {
		t.Fatalf("setting the retention returned error: %v", err)
	}
	want := []string{"PUT " + path + ` {"objectLock":{"status":"enabled","rule":{"mode":"governance","period":"P1D"}}}`}
	if got := objectLockWrites(t, project); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("setting the retention sent\n%v\nwant\n%v", got, want)
	}

	project.resetCalls()
	again, err := provision(context.Background(), retentionSettings(ovhRetentionGovernance, 1, "alpha"))
	if err != nil {
		t.Fatalf("second run returned error: %v", err)
	}
	if writes := project.writes(); len(writes) != 0 || again.Changed == nil || *again.Changed {
		t.Fatalf("a second run should change nothing, but it made %v", writes)
	}

	project.resetCalls()
	if _, err := provision(context.Background(), retentionSettings(ovhRetentionNone, 0, "alpha")); err != nil {
		t.Fatalf("removing the retention returned error: %v", err)
	}
	want = []string{"PUT " + path + ` {"objectLock":{"status":"enabled"}}`}
	if got := objectLockWrites(t, project); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("removing the retention sent\n%v\nwant\n%v", got, want)
	}
	if lock := project.containers["alpha"].ObjectLock; !ovhObjectLockOn(lock) || lock.Rule != nil {
		t.Fatalf("expected Object Lock on with no rule, got %+v", lock)
	}
}

func TestReconcileOVHSharedUsersCreatesObjectLockBuckets(t *testing.T) {
	project := newFakeOVHProject(t)
	addLockedBucket(project, "beta", nil)

	cfg := sharedSettings("alpha", "beta")
	cfg.OVHObjectLock = true
	result, err := provision(context.Background(), cfg)
	if err != nil {
		t.Fatalf("provision returned error: %v", err)
	}

	alpha := project.containers["alpha"]
	if !ovhObjectLockOn(alpha.ObjectLock) || alpha.ObjectLock.Rule != nil || alpha.Versioning != ovhVersioningStatusEnabled {
		t.Fatalf("alpha should be created versioned with Object Lock on and no rule, got %+v", alpha)
	}
	if project.containers["beta"].ObjectLock != nil {
		t.Fatal("beta's Object Lock setting was changed")
	}
	for _, write := range objectLockWrites(t, project) {
		if strings.Contains(write, "/storage/beta") {
			t.Errorf("beta got an Object Lock write: %s", write)
		}
	}
	for _, resource := range result.Resources {
		if resource.BucketName == "beta" && len(resource.Warnings) == 0 {
			t.Error("the run should say beta has no Object Lock")
		}
	}
}
