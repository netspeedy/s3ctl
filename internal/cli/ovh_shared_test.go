package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	ovhapi "github.com/ovh/go-ovh/ovh"
)

const fakeOVHService = "project"

type fakeOVHContainer struct {
	OwnerID    int64
	Versioning string
	ObjectLock *ovhStorageLockConfiguration
	Lifecycle  []json.RawMessage
	Created    map[string]any
}

// fakeOVHProject keeps users, policies, keys, containers and lifecycle rules in memory and answers
// the OVHcloud API paths s3ctl uses, so a second run sees what the first one wrote.
type fakeOVHProject struct {
	t          *testing.T
	nextUserID int64
	nextKey    int
	userOrder  []int64
	users      map[int64]*ovhUserDetail
	policies   map[int64]string
	keys       map[int64][]string
	containers map[string]*fakeOVHContainer
	calls      []recordedOVHCall
	// Users, by description, whose policy import or key creation fails.
	failPolicyFor map[string]bool
	failKeyFor    map[string]bool
}

func newFakeOVHProject(t *testing.T) *fakeOVHProject {
	t.Helper()
	project := &fakeOVHProject{
		t:             t,
		nextUserID:    1000,
		users:         map[int64]*ovhUserDetail{},
		policies:      map[int64]string{},
		keys:          map[int64][]string{},
		containers:    map[string]*fakeOVHContainer{},
		failPolicyFor: map[string]bool{},
		failKeyFor:    map[string]bool{},
	}
	previous := newOVHAPIClient
	newOVHAPIClient = func(settings) (ovhAPI, error) { return project, nil }
	t.Cleanup(func() { newOVHAPIClient = previous })
	return project
}

func (p *fakeOVHProject) addUser(description string) int64 {
	p.nextUserID++
	id := p.nextUserID
	p.users[id] = &ovhUserDetail{ID: id, Username: fmt.Sprintf("user-%d", id), Description: description, Status: "ok"}
	p.userOrder = append(p.userOrder, id)
	return id
}

func (p *fakeOVHProject) addKey(userID int64) string {
	p.nextKey++
	access := fmt.Sprintf("ACCESS%d", p.nextKey)
	p.keys[userID] = append(p.keys[userID], access)
	return access
}

func (p *fakeOVHProject) addBucket(name string, ownerID int64, versioning string, rules ...string) {
	container := &fakeOVHContainer{OwnerID: ownerID, Versioning: versioning}
	for _, rule := range rules {
		container.Lifecycle = append(container.Lifecycle, json.RawMessage(rule))
	}
	p.containers[name] = container
}

func (p *fakeOVHProject) writes() []recordedOVHCall {
	writes := make([]recordedOVHCall, 0)
	for _, call := range p.calls {
		if call.Method != "GET" {
			writes = append(writes, call)
		}
	}
	return writes
}

func (p *fakeOVHProject) resetCalls() {
	p.calls = nil
}

func fakeOVHNotFound(path string) error {
	return &ovhapi.APIError{Code: http.StatusNotFound, Message: "not found: " + path}
}

func roundTripJSON(t *testing.T, value, target any) {
	t.Helper()
	if target == nil {
		return
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal fake response: %v", err)
	}
	if err := json.Unmarshal(encoded, target); err != nil {
		t.Fatalf("unmarshal fake response into %T: %v", target, err)
	}
}

func (p *fakeOVHProject) route(path string) (string, []string) {
	prefix := "/cloud/project/" + fakeOVHService + "/"
	rest, ok := strings.CutPrefix(path, prefix)
	if !ok {
		p.t.Fatalf("unexpected OVH path %s", path)
	}
	parts := strings.Split(rest, "/")
	if parts[0] == "region" {
		if len(parts) < 3 || parts[1] != "UK" || parts[2] != "storage" {
			p.t.Fatalf("unexpected OVH region path %s", path)
		}
		return "storage", parts[3:]
	}
	if parts[0] != "user" {
		p.t.Fatalf("unexpected OVH path %s", path)
	}
	return "user", parts[1:]
}

func (p *fakeOVHProject) userByPath(idPart string) (*ovhUserDetail, error) {
	id, err := strconv.ParseInt(idPart, 10, 64)
	if err != nil {
		return nil, err
	}
	user, ok := p.users[id]
	if !ok {
		return nil, fakeOVHNotFound("user " + idPart)
	}
	return user, nil
}

func (p *fakeOVHProject) GetWithContext(_ context.Context, path string, response any) error {
	p.calls = append(p.calls, recordedOVHCall{Method: "GET", Path: path})
	kind, parts := p.route(path)
	switch {
	case kind == "user" && len(parts) == 0:
		users := make([]ovhUserDetail, 0, len(p.userOrder))
		for _, id := range p.userOrder {
			if user, ok := p.users[id]; ok {
				users = append(users, *user)
			}
		}
		roundTripJSON(p.t, users, response)
	case kind == "user" && len(parts) == 1:
		user, err := p.userByPath(parts[0])
		if err != nil {
			return err
		}
		roundTripJSON(p.t, user, response)
	case kind == "user" && len(parts) == 2 && parts[1] == "policy":
		user, err := p.userByPath(parts[0])
		if err != nil {
			return err
		}
		policy, ok := p.policies[user.ID]
		if !ok {
			return fakeOVHNotFound(path)
		}
		roundTripJSON(p.t, map[string]string{"policy": policy}, response)
	case kind == "user" && len(parts) == 2 && parts[1] == "s3Credentials":
		user, err := p.userByPath(parts[0])
		if err != nil {
			return err
		}
		keys := make([]map[string]string, 0)
		for _, access := range p.keys[user.ID] {
			keys = append(keys, map[string]string{"access": access, "userId": parts[0]})
		}
		roundTripJSON(p.t, keys, response)
	case kind == "storage" && len(parts) == 1:
		container, ok := p.containers[parts[0]]
		if !ok {
			return fakeOVHNotFound(path)
		}
		body := map[string]any{"name": parts[0], "ownerId": container.OwnerID, "region": "UK", "objects": []any{}}
		if container.Versioning != "" {
			body["versioning"] = map[string]string{"status": container.Versioning}
		}
		if container.ObjectLock != nil {
			body["objectLock"] = container.ObjectLock
		}
		roundTripJSON(p.t, body, response)
	case kind == "storage" && len(parts) == 2 && parts[1] == "lifecycle":
		container, ok := p.containers[parts[0]]
		if !ok || len(container.Lifecycle) == 0 {
			return fakeOVHNotFound(path)
		}
		roundTripJSON(p.t, map[string]any{"rules": container.Lifecycle}, response)
	default:
		p.t.Fatalf("unexpected GET %s", path)
	}
	return nil
}

func (p *fakeOVHProject) PostWithContext(_ context.Context, path string, body, response any) error {
	p.calls = append(p.calls, recordedOVHCall{Method: "POST", Path: path, Body: body})
	kind, parts := p.route(path)
	switch {
	case kind == "user" && len(parts) == 0:
		var creation ovhProjectUserCreation
		roundTripJSON(p.t, body, &creation)
		id := p.addUser(creation.Description)
		roundTripJSON(p.t, p.users[id], response)
	case kind == "user" && len(parts) == 2 && parts[1] == "policy":
		user, err := p.userByPath(parts[0])
		if err != nil {
			return err
		}
		if p.failPolicyFor[user.Description] {
			return &ovhapi.APIError{Code: http.StatusInternalServerError, Message: "policy import failed"}
		}
		var update ovhUserS3PolicyUpdate
		roundTripJSON(p.t, body, &update)
		if !json.Valid([]byte(update.Policy)) {
			p.t.Fatalf("imported policy isn't JSON: %s", update.Policy)
		}
		if err := checkOVHUserPolicyActions(update.Policy, user.Description); err != nil {
			return &ovhapi.APIError{Code: http.StatusBadRequest, Message: err.Error()}
		}
		p.policies[user.ID] = update.Policy
	case kind == "user" && len(parts) == 2 && parts[1] == "s3Credentials":
		user, err := p.userByPath(parts[0])
		if err != nil {
			return err
		}
		if p.failKeyFor[user.Description] {
			return &ovhapi.APIError{Code: http.StatusInternalServerError, Message: "key creation failed"}
		}
		access := p.addKey(user.ID)
		roundTripJSON(p.t, map[string]string{"access": access, "secret": "SECRET-" + access}, response)
	case kind == "storage" && len(parts) == 0:
		var creation map[string]any
		roundTripJSON(p.t, body, &creation)
		name, _ := creation["name"].(string)
		if _, exists := p.containers[name]; exists {
			return &ovhapi.APIError{Code: http.StatusConflict, Message: "container exists"}
		}
		var typed ovhStorageContainerCreation
		roundTripJSON(p.t, body, &typed)
		container := &fakeOVHContainer{OwnerID: typed.OwnerID, Created: creation}
		if typed.Versioning != nil {
			container.Versioning = typed.Versioning.Status
		}
		if typed.Lifecycle != nil {
			container.Lifecycle = typed.Lifecycle.Rules
		}
		container.ObjectLock = typed.ObjectLock
		p.containers[name] = container
		p.addKey(typed.OwnerID)
		roundTripJSON(p.t, map[string]any{"name": name, "ownerId": typed.OwnerID}, response)
	default:
		p.t.Fatalf("unexpected POST %s", path)
	}
	return nil
}

func (p *fakeOVHProject) PutWithContext(_ context.Context, path string, body, _ any) error {
	p.calls = append(p.calls, recordedOVHCall{Method: "PUT", Path: path, Body: body})
	kind, parts := p.route(path)
	switch {
	case kind == "storage" && len(parts) == 1:
		container, ok := p.containers[parts[0]]
		if !ok {
			return fakeOVHNotFound(path)
		}
		var update map[string]json.RawMessage
		roundTripJSON(p.t, body, &update)
		if len(update) != 1 {
			p.t.Fatalf("expected a container update of one setting, got %v", update)
		}
		switch {
		case update["versioning"] != nil:
			var versioning ovhStorageVersioningObject
			roundTripJSON(p.t, update["versioning"], &versioning)
			container.Versioning = versioning.Status
		case update["objectLock"] != nil:
			if !ovhObjectLockOn(container.ObjectLock) {
				return &ovhapi.APIError{Code: http.StatusConflict, Message: "object lock must be enabled at bucket creation"}
			}
			var lock ovhStorageLockConfiguration
			roundTripJSON(p.t, update["objectLock"], &lock)
			container.ObjectLock = &lock
		default:
			p.t.Fatalf("unexpected container update %v", update)
		}
	case kind == "storage" && len(parts) == 2 && parts[1] == "lifecycle":
		container, ok := p.containers[parts[0]]
		if !ok {
			return fakeOVHNotFound(path)
		}
		if container.Versioning != ovhVersioningStatusEnabled {
			return &ovhapi.APIError{Code: http.StatusBadRequest, Message: "versioning must be enabled first"}
		}
		var lifecycle ovhLifecycleConfiguration
		roundTripJSON(p.t, body, &lifecycle)
		container.Lifecycle = lifecycle.Rules
	default:
		p.t.Fatalf("unexpected PUT %s", path)
	}
	return nil
}

func (p *fakeOVHProject) DeleteWithContext(_ context.Context, path string, _ any) error {
	p.calls = append(p.calls, recordedOVHCall{Method: "DELETE", Path: path})
	kind, parts := p.route(path)
	if kind == "user" && len(parts) == 1 {
		user, err := p.userByPath(parts[0])
		if err != nil {
			return err
		}
		delete(p.users, user.ID)
		return nil
	}
	if kind == "user" && len(parts) == 3 && parts[1] == "s3Credentials" {
		user, err := p.userByPath(parts[0])
		if err != nil {
			return err
		}
		remaining := slices.DeleteFunc(slices.Clone(p.keys[user.ID]), func(access string) bool { return access == parts[2] })
		if len(remaining) == len(p.keys[user.ID]) {
			return fakeOVHNotFound(path)
		}
		p.keys[user.ID] = remaining
		return nil
	}
	p.t.Fatalf("unexpected DELETE %s", path)
	return nil
}

func sharedSettings(buckets ...string) settings {
	return settings{
		Provider:              providerOVH,
		Buckets:               buckets,
		Region:                "UK",
		OVHServiceName:        fakeOVHService,
		OVHUserRole:           defaultOVHUserRole,
		NoncurrentVersionDays: defaultNoncurrentVersionExpirationDays,
		AbortMultipartDays:    defaultAbortIncompleteMultipartDays,
		OVHSharedUsers: map[string]string{
			"offsite-mirror":   "mirror-writer",
			"backup-freshness": "list-only",
		},
	}
}

func policyDocument(t *testing.T, policy string) ovhUserS3PolicyDocument {
	t.Helper()
	var document ovhUserS3PolicyDocument
	if err := json.Unmarshal([]byte(policy), &document); err != nil {
		t.Fatalf("policy isn't JSON: %v\n%s", err, policy)
	}
	return document
}

func statementsWithEffect(document ovhUserS3PolicyDocument, effect string) []ovhUserS3PolicyStatement {
	statements := make([]ovhUserS3PolicyStatement, 0)
	for _, statement := range document.Statement {
		if statement.Effect == effect {
			statements = append(statements, statement)
		}
	}
	return statements
}

func deniedEverywhere(document ovhUserS3PolicyDocument) []string {
	denied := make([]string, 0)
	for _, statement := range statementsWithEffect(document, "Deny") {
		if reflect.DeepEqual(statement.Resource, []string{"*"}) {
			denied = append(denied, statement.Action...)
		}
	}
	return denied
}

func TestBuildOVHSharedUserPolicyMirrorWriter(t *testing.T) {
	policy, err := buildOVHSharedUserPolicy(ovhSharedRoleMirrorWriter, []string{"alpha", "beta"})
	if err != nil {
		t.Fatalf("buildOVHSharedUserPolicy returned error: %v", err)
	}
	document := policyDocument(t, policy)

	allows := statementsWithEffect(document, "Allow")
	if len(allows) != 1 {
		t.Fatalf("expected one allow statement, got %s", policy)
	}
	wantActions := []string{
		"s3:AbortMultipartUpload", "s3:DeleteObject", "s3:GetBucketLocation", "s3:GetObject",
		"s3:ListBucket", "s3:ListBucketMultipartUploads", "s3:ListMultipartUploadParts", "s3:PutObject",
	}
	if !reflect.DeepEqual(allows[0].Action, wantActions) {
		t.Fatalf("mirror-writer allows %v, want %v", allows[0].Action, wantActions)
	}
	wantResources := []string{"arn:aws:s3:::alpha", "arn:aws:s3:::alpha/*", "arn:aws:s3:::beta", "arn:aws:s3:::beta/*"}
	if !reflect.DeepEqual(allows[0].Resource, wantResources) {
		t.Fatalf("mirror-writer reaches %v, want %v", allows[0].Resource, wantResources)
	}

	denied := deniedEverywhere(document)
	for _, action := range []string{
		"s3:ListAllMyBuckets",
		"s3:PutLifecycleConfiguration",
		"s3:PutBucketVersioning",
		"s3:PutBucketObjectLockConfiguration",
		"s3:PutObjectRetention",
		"s3:PutObjectLegalHold",
		"s3:BypassGovernanceRetention",
		"s3:CreateBucket",
		"s3:DeleteBucket",
		"s3:PutBucketAcl",
		"s3:PutObjectAcl",
		"s3:PutReplicationConfiguration",
	} {
		if !slices.Contains(denied, action) {
			t.Errorf("mirror-writer policy doesn't deny %s everywhere: %s", action, policy)
		}
	}
	for _, action := range wantActions {
		if slices.Contains(denied, action) {
			t.Errorf("mirror-writer policy denies %s, which it also allows", action)
		}
	}
}

func TestBuildOVHSharedUserPolicyListOnly(t *testing.T) {
	policy, err := buildOVHSharedUserPolicy(ovhSharedRoleListOnly, []string{"alpha", "beta"})
	if err != nil {
		t.Fatalf("buildOVHSharedUserPolicy returned error: %v", err)
	}
	document := policyDocument(t, policy)

	allows := statementsWithEffect(document, "Allow")
	if len(allows) != 1 {
		t.Fatalf("expected one allow statement, got %s", policy)
	}
	if want := []string{"s3:GetBucketLocation", "s3:ListBucket"}; !reflect.DeepEqual(allows[0].Action, want) {
		t.Fatalf("list-only allows %v, want %v", allows[0].Action, want)
	}
	if want := []string{"arn:aws:s3:::alpha", "arn:aws:s3:::beta"}; !reflect.DeepEqual(allows[0].Resource, want) {
		t.Fatalf("list-only reaches %v, want only the buckets %v", allows[0].Resource, want)
	}

	denied := deniedEverywhere(document)
	for _, action := range []string{"s3:GetObject", "s3:PutObject", "s3:DeleteObject", "s3:ListBucketVersions", "s3:ListAllMyBuckets"} {
		if !slices.Contains(denied, action) {
			t.Errorf("list-only policy doesn't deny %s everywhere: %s", action, policy)
		}
	}
}

func TestBuildOVHSharedUserPolicyReadOnly(t *testing.T) {
	policy, err := buildOVHSharedUserPolicy(ovhSharedRoleReadOnly, []string{"alpha", "beta"})
	if err != nil {
		t.Fatalf("buildOVHSharedUserPolicy returned error: %v", err)
	}
	document := policyDocument(t, policy)

	allows := statementsWithEffect(document, "Allow")
	if len(allows) != 1 {
		t.Fatalf("expected one allow statement, got %s", policy)
	}
	wantActions := []string{"s3:GetBucketLocation", "s3:GetObject", "s3:ListBucket"}
	if !reflect.DeepEqual(allows[0].Action, wantActions) {
		t.Fatalf("read-only allows %v, want %v", allows[0].Action, wantActions)
	}
	wantResources := []string{"arn:aws:s3:::alpha", "arn:aws:s3:::alpha/*", "arn:aws:s3:::beta", "arn:aws:s3:::beta/*"}
	if !reflect.DeepEqual(allows[0].Resource, wantResources) {
		t.Fatalf("read-only reaches %v, want %v", allows[0].Resource, wantResources)
	}

	denied := deniedEverywhere(document)
	for _, action := range []string{
		"s3:PutObject",
		"s3:DeleteObject",
		"s3:AbortMultipartUpload",
		"s3:ListBucketVersions",
		"s3:ListAllMyBuckets",
		"s3:PutLifecycleConfiguration",
		"s3:PutBucketVersioning",
		"s3:PutObjectRetention",
		"s3:CreateBucket",
		"s3:DeleteBucket",
	} {
		if !slices.Contains(denied, action) {
			t.Errorf("read-only policy doesn't deny %s everywhere: %s", action, policy)
		}
	}

	parsed, err := parseOVHSharedUserPolicy(policy)
	if err != nil {
		t.Fatalf("parseOVHSharedUserPolicy returned error: %v", err)
	}
	if parsed.role != ovhSharedRoleReadOnly || !reflect.DeepEqual(parsed.buckets, []string{"alpha", "beta"}) {
		t.Fatalf("parsed role %q and buckets %v, want read-only for alpha and beta", parsed.role, parsed.buckets)
	}
}

func TestParseOVHSharedUserPolicy(t *testing.T) {
	policy, err := buildOVHSharedUserPolicy(ovhSharedRoleMirrorWriter, []string{"beta", "alpha"})
	if err != nil {
		t.Fatalf("buildOVHSharedUserPolicy returned error: %v", err)
	}
	parsed, err := parseOVHSharedUserPolicy(policy)
	if err != nil {
		t.Fatalf("parseOVHSharedUserPolicy returned error: %v", err)
	}
	if !parsed.exists || parsed.role != ovhSharedRoleMirrorWriter || !reflect.DeepEqual(parsed.buckets, []string{"alpha", "beta"}) {
		t.Fatalf("parsed %+v from s3ctl's own policy", parsed)
	}

	for _, empty := range []string{"", "  ", "null", "{}", `{"Statement":[]}`} {
		parsed, err := parseOVHSharedUserPolicy(empty)
		if err != nil || parsed.exists {
			t.Errorf("parseOVHSharedUserPolicy(%q) = %+v, %v; want no policy", empty, parsed, err)
		}
	}

	bucketPolicy, err := buildOVHUserS3Policy("alpha", "readWrite", nil)
	if err != nil {
		t.Fatalf("buildOVHUserS3Policy returned error: %v", err)
	}
	handMade := `{"Statement":[{"Sid":"NeverDelete","Effect":"Deny","Action":"s3:DeleteObject","Resource":"*"}]}`
	for _, foreign := range []string{bucketPolicy, handMade, "not json"} {
		if _, err := parseOVHSharedUserPolicy(foreign); err == nil {
			t.Errorf("parseOVHSharedUserPolicy accepted a policy s3ctl didn't write for a shared user: %s", foreign)
		}
	}
}

func TestOVHPolicyMatchesIgnoresFormatting(t *testing.T) {
	policy, err := buildOVHSharedUserPolicy(ovhSharedRoleListOnly, []string{"alpha", "beta"})
	if err != nil {
		t.Fatalf("buildOVHSharedUserPolicy returned error: %v", err)
	}
	reformatted := `{
		"Version": "2012-10-17",
		"Statement": [
			{"Sid": "AllowListOnly", "Effect": "Allow", "Action": ["s3:ListBucket", "s3:GetBucketLocation"], "Resource": ["arn:aws:s3:::beta", "arn:aws:s3:::alpha"]},
			{"Sid": "DenyListAllMyBuckets", "Effect": "Deny", "Action": "s3:ListAllMyBuckets", "Resource": "*"},
			` + statementJSON(t, policy, "DenyOtherActions") + `
		]
	}`
	parsed, err := parseOVHSharedUserPolicy(reformatted)
	if err != nil {
		t.Fatalf("parseOVHSharedUserPolicy returned error: %v", err)
	}
	if !ovhPolicyMatches(parsed.statements, policy) {
		t.Fatal("a reordered copy of the same policy should match")
	}

	wider, err := buildOVHSharedUserPolicy(ovhSharedRoleListOnly, []string{"alpha", "beta", "gamma"})
	if err != nil {
		t.Fatalf("buildOVHSharedUserPolicy returned error: %v", err)
	}
	if ovhPolicyMatches(parsed.statements, wider) {
		t.Fatal("a policy with another bucket shouldn't match")
	}
}

func statementJSON(t *testing.T, policy, sid string) string {
	t.Helper()
	for _, statement := range policyDocument(t, policy).Statement {
		if statement.Sid == sid {
			encoded, err := json.Marshal(statement)
			if err != nil {
				t.Fatalf("marshal statement: %v", err)
			}
			return string(encoded)
		}
	}
	t.Fatalf("policy has no statement %s", sid)
	return ""
}

func TestMergeOVHLifecycleRules(t *testing.T) {
	desired := desiredOVHLifecycleRules(settings{NoncurrentVersionDays: 30, AbortMultipartDays: 1})

	rules, changes, err := mergeOVHLifecycleRules("alpha", nil, desired)
	if err != nil {
		t.Fatalf("mergeOVHLifecycleRules returned error: %v", err)
	}
	wantRules := []string{
		`{"id":"s3ctl-expire-noncurrent-versions","status":"enabled","filter":{},"noncurrentVersionExpiration":{"noncurrentDays":30}}`,
		`{"id":"s3ctl-abort-incomplete-multipart-uploads","status":"enabled","filter":{},"abortIncompleteMultipartUpload":{"daysAfterInitiation":1}}`,
	}
	if got := rawStrings(rules); !reflect.DeepEqual(got, wantRules) {
		t.Fatalf("rules for a bucket with none:\n%v\nwant\n%v", got, wantRules)
	}
	if len(changes) != 2 {
		t.Fatalf("expected two changes, got %v", changes)
	}

	// The shape OVHcloud is likely to return, with defaults filled in, must count as already set.
	asReturned := []json.RawMessage{
		json.RawMessage(`{"id":"keep-logs","status":"enabled","filter":{"prefix":"logs/"},"expiration":{"days":90}}`),
		json.RawMessage(`{"id":"s3ctl-expire-noncurrent-versions","status":"enabled","filter":{"prefix":""},"expiration":null,"transitions":[],"noncurrentVersionTransitions":[],"noncurrentVersionExpiration":{"noncurrentDays":30,"newerNoncurrentVersions":null},"abortIncompleteMultipartUpload":null}`),
		json.RawMessage(`{"id":"s3ctl-abort-incomplete-multipart-uploads","status":"enabled","abortIncompleteMultipartUpload":{"daysAfterInitiation":1}}`),
	}
	rules, changes, err = mergeOVHLifecycleRules("alpha", asReturned, desired)
	if err != nil {
		t.Fatalf("mergeOVHLifecycleRules returned error: %v", err)
	}
	if len(changes) != 0 {
		t.Fatalf("expected no changes for rules already in place, got %v", changes)
	}
	if !reflect.DeepEqual(rawStrings(rules), rawStrings(asReturned)) {
		t.Fatal("rules already in place should be kept exactly as returned")
	}

	stale := []json.RawMessage{
		asReturned[0],
		json.RawMessage(`{"id":"s3ctl-expire-noncurrent-versions","status":"enabled","filter":{},"noncurrentVersionExpiration":{"noncurrentDays":7}}`),
		json.RawMessage(`{"id":"s3ctl-expire-noncurrent-versions","status":"enabled","filter":{},"noncurrentVersionExpiration":{"noncurrentDays":30}}`),
	}
	rules, changes, err = mergeOVHLifecycleRules("alpha", stale, desired)
	if err != nil {
		t.Fatalf("mergeOVHLifecycleRules returned error: %v", err)
	}
	wantMerged := []string{string(asReturned[0]), wantRules[0], wantRules[1]}
	if got := rawStrings(rules); !reflect.DeepEqual(got, wantMerged) {
		t.Fatalf("merged rules:\n%v\nwant\n%v", got, wantMerged)
	}
	if len(changes) != 3 {
		t.Fatalf("expected an update, a duplicate removal and an add, got %v", changes)
	}
}

func rawStrings(values []json.RawMessage) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, string(value))
	}
	return out
}

func TestReconcileOVHSharedUsersCreatesThenChangesNothing(t *testing.T) {
	project := newFakeOVHProject(t)
	cfg := sharedSettings("alpha", "beta")
	cfg.OVHEncryptData = true
	cfg.OVHEncryptDataSet = true

	result, err := provision(context.Background(), cfg)
	if err != nil {
		t.Fatalf("provision returned error: %v", err)
	}
	if result.Changed == nil || !*result.Changed {
		t.Fatalf("expected the first run to report changes, got %+v", result)
	}

	for _, bucket := range []string{"alpha", "beta"} {
		container := project.containers[bucket]
		if container == nil {
			t.Fatalf("bucket %s wasn't created", bucket)
		}
		owner := project.users[container.OwnerID]
		if owner == nil || owner.Description != bucket {
			t.Fatalf("bucket %s should be owned by a user described as %s, got %+v", bucket, bucket, owner)
		}
		if len(project.keys[owner.ID]) != 0 {
			t.Errorf("bucket %s's owner was given an access key", bucket)
		}
		if container.Versioning != ovhVersioningStatusEnabled {
			t.Errorf("bucket %s was created with versioning %q", bucket, container.Versioning)
		}
		if len(container.Lifecycle) != 2 {
			t.Errorf("bucket %s was created with lifecycle rules %v", bucket, rawStrings(container.Lifecycle))
		}
		if encryption, _ := container.Created["encryption"].(map[string]any); encryption["sseAlgorithm"] != "AES256" {
			t.Errorf("bucket %s was created without the requested encryption: %v", bucket, container.Created)
		}
	}

	if len(result.SharedUsers) != 2 {
		t.Fatalf("expected two shared users, got %+v", result.SharedUsers)
	}
	for _, shared := range result.SharedUsers {
		if !shared.Created || shared.AccessKeyID == "" || shared.SecretAccessKey == "" {
			t.Errorf("shared user %s should be created with a key shown once, got %+v", shared.Name, shared)
		}
		id, _ := strconv.ParseInt(shared.UserID, 10, 64)
		parsed, err := parseOVHSharedUserPolicy(project.policies[id])
		if err != nil {
			t.Fatalf("shared user %s has a policy s3ctl can't read back: %v", shared.Name, err)
		}
		if parsed.role != shared.Role || !reflect.DeepEqual(parsed.buckets, []string{"alpha", "beta"}) {
			t.Errorf("shared user %s has role %s over %v", shared.Name, parsed.role, parsed.buckets)
		}
	}

	project.resetCalls()
	again, err := provision(context.Background(), cfg)
	if err != nil {
		t.Fatalf("second provision returned error: %v", err)
	}
	if writes := project.writes(); len(writes) != 0 {
		t.Fatalf("a second run should change nothing, but it made %v", writes)
	}
	if again.Changed == nil || *again.Changed {
		t.Fatalf("expected the second run to report no changes, got %+v", again)
	}
	for _, shared := range again.SharedUsers {
		if shared.SecretAccessKey != "" {
			t.Errorf("a second run must not mint or show a key for %s", shared.Name)
		}
	}
}

func TestReconcileOVHSharedUsersAddsABucketToBothPolicies(t *testing.T) {
	project := newFakeOVHProject(t)
	if _, err := provision(context.Background(), sharedSettings("alpha", "beta")); err != nil {
		t.Fatalf("first provision returned error: %v", err)
	}

	project.resetCalls()
	result, err := provision(context.Background(), sharedSettings("gamma"))
	if err != nil {
		t.Fatalf("provision returned error: %v", err)
	}
	if project.containers["gamma"] == nil {
		t.Fatal("gamma wasn't created")
	}
	for _, shared := range result.SharedUsers {
		if shared.Created {
			t.Errorf("shared user %s should have been reused", shared.Name)
		}
		if !reflect.DeepEqual(shared.Buckets, []string{"alpha", "beta", "gamma"}) || !reflect.DeepEqual(shared.BucketsAdded, []string{"gamma"}) {
			t.Errorf("shared user %s: buckets %v, added %v", shared.Name, shared.Buckets, shared.BucketsAdded)
		}
		id, _ := strconv.ParseInt(shared.UserID, 10, 64)
		parsed, err := parseOVHSharedUserPolicy(project.policies[id])
		if err != nil || !reflect.DeepEqual(parsed.buckets, []string{"alpha", "beta", "gamma"}) {
			t.Errorf("shared user %s's stored policy covers %v (%v)", shared.Name, parsed.buckets, err)
		}
	}
	for _, call := range project.writes() {
		if strings.HasSuffix(call.Path, "/s3Credentials") {
			t.Errorf("adding a bucket created an access key: %s", call.Path)
		}
	}
}

func keyCount(project *fakeOVHProject) int {
	count := 0
	for _, keys := range project.keys {
		count += len(keys)
	}
	return count
}

func TestReconcileOVHSharedUsersCreatesKeysOnlyOnceEverythingElseWorked(t *testing.T) {
	project := newFakeOVHProject(t)
	project.failPolicyFor["offsite-mirror"] = true

	if _, err := provision(context.Background(), sharedSettings("alpha")); err == nil {
		t.Fatal("expected the failed policy import to fail the run")
	}
	if got := keyCount(project); got != 0 {
		t.Fatalf("a run that failed before its keys were shown left %d key(s) behind", got)
	}

	delete(project.failPolicyFor, "offsite-mirror")
	result, err := provision(context.Background(), sharedSettings("alpha"))
	if err != nil {
		t.Fatalf("rerun returned error: %v", err)
	}
	for _, shared := range result.SharedUsers {
		if shared.SecretAccessKey == "" {
			t.Errorf("the rerun should create and show a key for %s", shared.Name)
		}
	}
}

func TestReconcileOVHSharedUsersDeletesItsKeysWhenALaterKeyFails(t *testing.T) {
	project := newFakeOVHProject(t)
	project.failKeyFor["offsite-mirror"] = true

	if _, err := provision(context.Background(), sharedSettings("alpha")); err == nil {
		t.Fatal("expected the failed key to fail the run")
	}
	if got := keyCount(project); got != 0 {
		t.Fatalf("the key created before the failure should have been deleted, %d left", got)
	}
}

func TestReconcileOVHSharedUsersDryRunOnlyReads(t *testing.T) {
	project := newFakeOVHProject(t)
	owner := project.addUser("archives")
	project.addBucket("archives", owner, "", `{"id":"keep-logs","status":"enabled","filter":{"prefix":"logs/"},"expiration":{"days":90}}`)
	mirror := project.addUser("offsite-mirror")
	project.addKey(mirror)
	writerPolicy, err := buildOVHSharedUserPolicy(ovhSharedRoleMirrorWriter, []string{"netspeedy"})
	if err != nil {
		t.Fatalf("buildOVHSharedUserPolicy returned error: %v", err)
	}
	project.policies[mirror] = writerPolicy

	cfg := sharedSettings("archives", "new-bucket")
	cfg.DryRun = true
	result, err := provision(context.Background(), cfg)
	if err != nil {
		t.Fatalf("provision returned error: %v", err)
	}
	if writes := project.writes(); len(writes) != 0 {
		t.Fatalf("a dry run must only read, but it made %v", writes)
	}
	if result.Changed == nil || !*result.Changed {
		t.Fatalf("expected the dry run to report pending changes, got %+v", result)
	}

	byBucket := map[string]resourceResult{}
	for _, resource := range result.Resources {
		byBucket[resource.BucketName] = resource
	}
	if got := len(byBucket["archives"].Changes); got != 3 {
		t.Errorf("archives should need versioning and two lifecycle rules, got %v", byBucket["archives"].Changes)
	}
	if !byBucket["new-bucket"].Created || len(byBucket["new-bucket"].Changes) != 4 {
		t.Errorf("new-bucket should need an owner, the bucket and two rules, got %+v", byBucket["new-bucket"])
	}
	for _, shared := range result.SharedUsers {
		switch shared.Name {
		case "offsite-mirror":
			if shared.Created || !reflect.DeepEqual(shared.BucketsAdded, []string{"archives", "new-bucket"}) || shared.AccessKeyID != "" {
				t.Errorf("offsite-mirror plan: %+v", shared)
			}
		case "backup-freshness":
			if !shared.Created || shared.AccessKeyID != generatedOnApply {
				t.Errorf("backup-freshness plan: %+v", shared)
			}
		}
	}
}

func TestReconcileOVHSharedUsersFixesAnExistingBucketInOrder(t *testing.T) {
	project := newFakeOVHProject(t)
	owner := project.addUser("archives")
	project.addKey(owner)
	foreign := `{"id":"keep-logs","status":"enabled","filter":{"prefix":"logs/"},"expiration":{"days":90}}`
	project.addBucket("archives", owner, "suspended", foreign)

	if _, err := provision(context.Background(), sharedSettings("archives")); err != nil {
		t.Fatalf("provision returned error: %v", err)
	}

	bucketWrites := make([]string, 0)
	for _, call := range project.writes() {
		if strings.Contains(call.Path, "/storage/") {
			bucketWrites = append(bucketWrites, call.Method+" "+call.Path)
		}
	}
	want := []string{
		"PUT /cloud/project/project/region/UK/storage/archives",
		"PUT /cloud/project/project/region/UK/storage/archives/lifecycle",
	}
	if !reflect.DeepEqual(bucketWrites, want) {
		t.Fatalf("bucket writes %v, want versioning before lifecycle %v", bucketWrites, want)
	}
	container := project.containers["archives"]
	if container.Versioning != ovhVersioningStatusEnabled {
		t.Errorf("versioning is %q", container.Versioning)
	}
	if len(container.Lifecycle) != 3 || string(container.Lifecycle[0]) != foreign {
		t.Errorf("lifecycle rules should keep the existing rule first, got %v", rawStrings(container.Lifecycle))
	}
	if len(project.keys[owner]) != 1 {
		t.Errorf("the existing owner's keys should be left alone, got %v", project.keys[owner])
	}
}

func TestReconcileOVHSharedUsersRefusals(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*fakeOVHProject)
		want  string
	}{
		{
			name: "bucket owned by an application user",
			setup: func(p *fakeOVHProject) {
				p.addBucket("alpha", p.addUser("some-app"), "enabled")
			},
			want: "does not look bucket-dedicated",
		},
		{
			name: "bucket owned by a shared user",
			setup: func(p *fakeOVHProject) {
				p.addBucket("alpha", p.addUser("offsite-mirror"), "enabled")
			},
			want: "shared user \"offsite-mirror\" owns it",
		},
		{
			name: "shared user with another role",
			setup: func(p *fakeOVHProject) {
				id := p.addUser("offsite-mirror")
				policy, _ := buildOVHSharedUserPolicy(ovhSharedRoleListOnly, []string{"alpha"})
				p.policies[id] = policy
			},
			want: "from list-only to mirror-writer",
		},
		{
			name: "shared user with a hand-made policy",
			setup: func(p *fakeOVHProject) {
				id := p.addUser("offsite-mirror")
				p.policies[id] = `{"Statement":[{"Sid":"Everything","Effect":"Allow","Action":["s3:*"],"Resource":["*"]}]}`
			},
			want: "wasn't written by s3ctl",
		},
		{
			name: "two users with the shared name",
			setup: func(p *fakeOVHProject) {
				p.addUser("offsite-mirror")
				p.addUser("offsite-mirror")
			},
			want: "delete the duplicates",
		},
		{
			name: "missing bucket whose old owner still has a key",
			setup: func(p *fakeOVHProject) {
				p.addKey(p.addUser("alpha"))
			},
			want: "has 1 access key(s)",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			project := newFakeOVHProject(t)
			test.setup(project)
			project.resetCalls()

			_, err := provision(context.Background(), sharedSettings("alpha"))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected an error containing %q, got %v", test.want, err)
			}
			if writes := project.writes(); len(writes) != 0 {
				t.Fatalf("a refused run must not write anything, but it made %v", writes)
			}
		})
	}
}

func TestReconcileOVHSharedUsersReusesAKeylessOwnerLeftBehind(t *testing.T) {
	project := newFakeOVHProject(t)
	leftover := project.addUser("alpha")

	if _, err := provision(context.Background(), sharedSettings("alpha")); err != nil {
		t.Fatalf("provision returned error: %v", err)
	}
	if got := project.containers["alpha"].OwnerID; got != leftover {
		t.Fatalf("alpha is owned by %d, want the keyless user %d left by an earlier run", got, leftover)
	}
	if keys := project.keys[leftover]; len(keys) != 0 {
		t.Errorf("the reused owner kept the key OVHcloud made for it: %v", keys)
	}
}

func TestResolveSettingsForOVHSharedUsers(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "mirror.json")
	config := `{
		"provider": "ovh",
		"region": "UK",
		"ovh_service_name": "project",
		"ovh_shared_users": {"offsite-mirror": "mirror-writer", "backup-freshness": "list-only"},
		"noncurrent_version_expiration_days": 14
	}`
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, _, err := resolveSettings([]string{"--config", configPath, "--bucket", "alpha", "--abort-incomplete-multipart-days", "2"}, isolatedEnv(t, nil))
	if err != nil {
		t.Fatalf("resolveSettings returned error: %v", err)
	}
	wantUsers := map[string]string{"offsite-mirror": "mirror-writer", "backup-freshness": "list-only"}
	if !reflect.DeepEqual(cfg.OVHSharedUsers, wantUsers) || cfg.NoncurrentVersionDays != 14 || cfg.AbortMultipartDays != 2 {
		t.Fatalf("resolved %v, %d, %d", cfg.OVHSharedUsers, cfg.NoncurrentVersionDays, cfg.AbortMultipartDays)
	}

	base := []string{"--provider", "ovh", "--region", "UK", "--ovh-service-name", "project", "--bucket", "alpha"}
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"--bucket", "alpha", "--ovh-shared-user", "mirror=mirror-writer"}, "require --provider ovh"},
		{append(append([]string{}, base...), "--ovh-shared-user", "mirror=admin"), "use mirror-writer, read-only or list-only"},
		{append(append([]string{}, base...), "--ovh-shared-user", "mirror"), "--ovh-shared-user must be"},
		{append(append([]string{}, base...), "--ovh-shared-user", "mirror=mirror-writer", "--delete"), "not both"},
		{append(append([]string{}, base...), "--ovh-shared-user", "mirror=mirror-writer", "--noncurrent-version-expiration-days", "0"), "at least 1"},
		{append(append([]string{}, base...), "--noncurrent-version-expiration-days", "30"), "only apply to buckets managed with --ovh-shared-user"},
	} {
		if _, _, err := resolveSettings(test.args, isolatedEnv(t, nil)); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("resolveSettings(%v) = %v, want an error containing %q", test.args, err, test.want)
		}
	}
}

func TestMainWithEnvOVHSharedUsersDryRunJSON(t *testing.T) {
	project := newFakeOVHProject(t)

	var stdout, stderr bytes.Buffer
	exitCode := MainWithEnv([]string{
		"--provider", "ovh", "--region", "UK", "--ovh-service-name", fakeOVHService,
		"--bucket", "alpha",
		"--ovh-shared-user", "offsite-mirror=mirror-writer",
		"--dry-run", "--output", "json",
	}, isolatedEnv(t, nil), &stdout, &stderr)
	if exitCode != 0 {
		t.Fatalf("exit code %d, stderr %s, stdout %s", exitCode, stderr.String(), stdout.String())
	}
	if writes := project.writes(); len(writes) != 0 {
		t.Fatalf("a dry run must only read, but it made %v", writes)
	}

	var payload struct {
		DryRun      bool `json:"dry_run"`
		Changed     bool `json:"changed"`
		Resources   []resourceResult
		SharedUsers []struct {
			Name    string          `json:"name"`
			Policy  json.RawMessage `json:"policy"`
			Changes []string        `json:"changes"`
		} `json:"shared_users"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("output isn't JSON: %v\n%s", err, stdout.String())
	}
	if !payload.DryRun || !payload.Changed || len(payload.Resources) != 1 || len(payload.SharedUsers) != 1 {
		t.Fatalf("unexpected payload %s", stdout.String())
	}
	if _, err := parseOVHSharedUserPolicy(string(payload.SharedUsers[0].Policy)); err != nil {
		t.Fatalf("the planned policy in the output isn't one s3ctl reads back: %v", err)
	}
}
