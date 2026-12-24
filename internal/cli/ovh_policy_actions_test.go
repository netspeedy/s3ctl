package cli

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestEveryOVHUserPolicyUsesOnlyActionsOVHAccepts(t *testing.T) {
	for _, role := range sortedKeys(ovhSharedUserRoles) {
		policy, err := buildOVHSharedUserPolicy(role, []string{"alpha", "beta"})
		if err != nil {
			t.Fatalf("buildOVHSharedUserPolicy(%s) returned error: %v", role, err)
		}
		if err := checkOVHUserPolicyActions(policy, role); err != nil {
			t.Error(err)
		}
	}
	for _, role := range []string{"admin", "deny", "readOnly", "readWrite", "replication"} {
		for _, denied := range [][]string{nil, {"other"}} {
			policy, err := buildOVHUserS3Policy("alpha", role, denied)
			if err != nil {
				t.Fatalf("buildOVHUserS3Policy(%s) returned error: %v", role, err)
			}
			if err := checkOVHUserPolicyActions(policy, role); err != nil {
				t.Error(err)
			}
		}
	}
}

func TestCheckOVHUserPolicyActions(t *testing.T) {
	refused := `{"Statement":[{"Effect":"Deny","Action":["s3:GetObject","s3:DeleteObjectVersion"],"Resource":["*"]}]}`
	err := checkOVHUserPolicyActions(refused, "test")
	if err == nil || !strings.Contains(err.Error(), "s3:DeleteObjectVersion") || strings.Contains(err.Error(), "s3:GetObject") {
		t.Fatalf("expected only s3:DeleteObjectVersion to be refused, got %v", err)
	}
	for _, action := range []string{"s3:*", "s3:Get*", "s3:DeleteObjectVersion*"} {
		policy := `{"Statement":[{"Effect":"Deny","Action":["` + action + `"],"Resource":["*"]}]}`
		if err := checkOVHUserPolicyActions(policy, "test"); err != nil {
			t.Errorf("wildcard %s should be accepted: %v", action, err)
		}
	}
}

func TestReconcileOVHSharedUsersWritesNothingWhenOVHWouldRefuseAPolicy(t *testing.T) {
	previous := ovhMirrorWriterActions
	ovhMirrorWriterActions = append(slices.Clone(previous), "s3:DeleteObjectVersion")
	t.Cleanup(func() { ovhMirrorWriterActions = previous })

	project := newFakeOVHProject(t)
	_, err := provision(context.Background(), sharedSettings("alpha"))
	if err == nil || !strings.Contains(err.Error(), "s3:DeleteObjectVersion") {
		t.Fatalf("expected the run to refuse s3:DeleteObjectVersion, got %v", err)
	}
	if writes := project.writes(); len(writes) != 0 {
		t.Fatalf("a refused run must change nothing, but it made %v", writes)
	}
}

func TestProvisionWithOVHWritesNothingWhenOVHWouldRefuseAPolicy(t *testing.T) {
	previous := ovhS3PolicyObjectWriteActions
	ovhS3PolicyObjectWriteActions = append(slices.Clone(previous), "s3:DeleteObjectVersion")
	t.Cleanup(func() { ovhS3PolicyObjectWriteActions = previous })

	client := &mockOVHClient{}
	withMockOVHClient(t, client)
	_, err := provision(context.Background(), settings{
		Provider:             providerOVH,
		Buckets:              []string{"app-data"},
		Region:               "GRA",
		OVHServiceName:       "project123",
		OVHUserRole:          defaultOVHUserRole,
		OVHStoragePolicyRole: defaultOVHStoragePolicyRole,
	})
	if err == nil || !strings.Contains(err.Error(), "s3:DeleteObjectVersion") {
		t.Fatalf("expected the run to refuse s3:DeleteObjectVersion, got %v", err)
	}
	if len(client.calls) != 0 {
		t.Fatalf("a refused run must not call OVHcloud, but it made %v", client.calls)
	}
}

func TestProvisionWithOVHDeletesTheKeyOVHMadeForTheOwner(t *testing.T) {
	client := &mockOVHClient{
		credentialsByPath: map[string][]ovhS3Credentials{
			"/cloud/project/project123/user/1234/s3Credentials": {{Access: "OVHMADE"}},
		},
	}
	withMockOVHClient(t, client)

	result, err := provision(context.Background(), settings{
		Provider:             providerOVH,
		Buckets:              []string{"app-data"},
		Region:               "GRA",
		OVHServiceName:       "project123",
		OVHUserRole:          defaultOVHUserRole,
		OVHStoragePolicyRole: defaultOVHStoragePolicyRole,
	})
	if err != nil {
		t.Fatalf("provision returned error: %v", err)
	}

	paths := make([]string, 0, len(client.calls))
	for _, call := range client.calls {
		paths = append(paths, call.Method+" "+call.Path)
	}
	deleted := slices.Index(paths, "DELETE /cloud/project/project123/user/1234/s3Credentials/OVHMADE")
	created := slices.Index(paths, "POST /cloud/project/project123/user/1234/s3Credentials")
	if deleted < 0 || created < deleted {
		t.Fatalf("expected OVHcloud's key to be deleted before s3ctl creates its own, got %v", paths)
	}
	resource := result.Resources[0]
	if resource.ScopedCredentials == nil || resource.ScopedCredentials.AccessKeyID != "OVHACCESS" {
		t.Fatalf("expected s3ctl's own key to be handed back, got %+v", resource.ScopedCredentials)
	}
	if !slices.ContainsFunc(resource.Changes, func(change string) bool { return strings.Contains(change, "OVHMADE") }) {
		t.Errorf("expected the output to name the deleted key, got %v", resource.Changes)
	}
}

func TestProvisionWithOVHDeleteDryRunOnlyReads(t *testing.T) {
	client := &mockOVHClient{
		containersByPath: map[string]ovhStorageContainer{
			"/cloud/project/project123/region/GRA/storage/app-data": {
				Name:         "app-data",
				OwnerID:      1234,
				Versioning:   &ovhStorageVersioningObject{Status: "enabled"},
				Encryption:   &ovhStorageEncryptionObject{SSEAlgorithm: ovhStorageEncryptionAlgorithmAES256},
				ObjectsCount: 22,
			},
		},
		getUserByPath: map[string]ovhUserDetail{
			"/cloud/project/project123/user/1234": {ID: 1234, Description: "app-data", Status: "ok"},
		},
		credentialsByPath: map[string][]ovhS3Credentials{
			"/cloud/project/project123/user/1234/s3Credentials": {{Access: "OLDACCESS"}},
		},
	}
	withMockOVHClient(t, client)

	result, err := provision(context.Background(), settings{
		Provider:             providerOVH,
		Buckets:              []string{"app-data"},
		Region:               "GRA",
		OVHServiceName:       "project123",
		OVHUserRole:          defaultOVHUserRole,
		OVHStoragePolicyRole: defaultOVHStoragePolicyRole,
		DeleteBucket:         true,
		Force:                true,
		DryRun:               true,
	})
	if err != nil {
		t.Fatalf("provision returned error: %v", err)
	}
	for _, call := range client.calls {
		if call.Method != "GET" {
			t.Fatalf("a delete dry run must only read, but it made %s %s", call.Method, call.Path)
		}
	}
	resource := result.Resources[0]
	if !resource.VersioningEnabled || !resource.EncryptionEnabled {
		t.Errorf("expected versioning and encryption to be read from the bucket, got %+v", resource)
	}
	if resource.ObjectsToDelete == nil || *resource.ObjectsToDelete != 22 || resource.CredentialsToDelete == nil || *resource.CredentialsToDelete != 1 {
		t.Errorf("expected 22 objects and 1 key to delete, got %+v", resource)
	}
}
