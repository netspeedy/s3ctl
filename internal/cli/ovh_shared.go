package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const (
	ovhSharedRoleMirrorWriter = "mirror-writer"
	ovhSharedRoleListOnly     = "list-only"
	ovhSharedRoleReadOnly     = "read-only"

	ovhLifecycleRuleNoncurrentVersions = "s3ctl-expire-noncurrent-versions"
	ovhLifecycleRuleIncompleteUploads  = "s3ctl-abort-incomplete-multipart-uploads"
	ovhLifecycleStatusEnabled          = "enabled"
	ovhVersioningStatusEnabled         = "enabled"
)

var ovhSharedUserRoles = map[string]string{
	ovhSharedRoleMirrorWriter: "List, read, write and delete objects and run multipart uploads in every named bucket, but not change bucket settings; on OVHcloud a key that may delete objects may also delete their versions",
	ovhSharedRoleListOnly:     "List the objects in every named bucket and nothing else",
	ovhSharedRoleReadOnly:     "List and read the objects in every named bucket, as a restore needs, and nothing else",
}

var ovhSharedUserAllowSids = map[string]string{
	ovhSharedRoleMirrorWriter: "AllowMirrorWriter",
	ovhSharedRoleListOnly:     "AllowListOnly",
	ovhSharedRoleReadOnly:     "AllowReadOnly",
}

var ovhMirrorWriterActions = []string{
	"s3:AbortMultipartUpload",
	"s3:DeleteObject",
	"s3:GetBucketLocation",
	"s3:GetObject",
	"s3:ListBucket",
	"s3:ListBucketMultipartUploads",
	"s3:ListMultipartUploadParts",
	"s3:PutObject",
}

var ovhListOnlyActions = []string{
	"s3:GetBucketLocation",
	"s3:ListBucket",
}

var ovhReadOnlyActions = []string{
	"s3:GetBucketLocation",
	"s3:GetObject",
	"s3:ListBucket",
}

type ovhStorageContainerUpdate struct {
	Versioning *ovhStorageVersioningObject `json:"versioning,omitempty"`
}

type ovhLifecycleConfiguration struct {
	Rules []json.RawMessage `json:"rules"`
}

type ovhLifecycleRule struct {
	ID                             string                                      `json:"id"`
	Status                         string                                      `json:"status"`
	Filter                         *ovhLifecycleRuleFilter                     `json:"filter,omitempty"`
	Expiration                     *ovhLifecycleRuleExpiration                 `json:"expiration,omitempty"`
	Transitions                    []json.RawMessage                           `json:"transitions,omitempty"`
	NoncurrentVersionTransitions   []json.RawMessage                           `json:"noncurrentVersionTransitions,omitempty"`
	NoncurrentVersionExpiration    *ovhLifecycleNoncurrentVersionExpiration    `json:"noncurrentVersionExpiration,omitempty"`
	AbortIncompleteMultipartUpload *ovhLifecycleAbortIncompleteMultipartUpload `json:"abortIncompleteMultipartUpload,omitempty"`
}

type ovhLifecycleRuleFilter struct {
	Prefix                string            `json:"prefix,omitempty"`
	Tags                  map[string]string `json:"tags,omitempty"`
	ObjectSizeGreaterThan int64             `json:"objectSizeGreaterThan,omitempty"`
	ObjectSizeLessThan    int64             `json:"objectSizeLessThan,omitempty"`
}

type ovhLifecycleRuleExpiration struct {
	Date                      string `json:"date,omitempty"`
	Days                      int64  `json:"days,omitempty"`
	ExpiredObjectDeleteMarker bool   `json:"expiredObjectDeleteMarker,omitempty"`
}

type ovhLifecycleNoncurrentVersionExpiration struct {
	NoncurrentDays          int64 `json:"noncurrentDays,omitempty"`
	NewerNoncurrentVersions int64 `json:"newerNoncurrentVersions,omitempty"`
}

type ovhLifecycleAbortIncompleteMultipartUpload struct {
	DaysAfterInitiation int64 `json:"daysAfterInitiation"`
}

type policyStrings []string

func (values *policyStrings) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		*values = policyStrings{single}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return err
	}
	*values = many
	return nil
}

type ovhExistingPolicyStatement struct {
	Sid         string          `json:"Sid"`
	Effect      string          `json:"Effect"`
	Action      policyStrings   `json:"Action"`
	Resource    policyStrings   `json:"Resource"`
	NotAction   json.RawMessage `json:"NotAction,omitempty"`
	NotResource json.RawMessage `json:"NotResource,omitempty"`
	Principal   json.RawMessage `json:"Principal,omitempty"`
	Condition   json.RawMessage `json:"Condition,omitempty"`
}

type ovhExistingPolicyDocument struct {
	Statement []ovhExistingPolicyStatement `json:"Statement"`
}

type ovhSharedUserPolicy struct {
	exists     bool
	role       string
	buckets    []string
	statements []ovhExistingPolicyStatement
}

func normalizeOVHSharedUserRole(role string) string {
	return strings.ToLower(strings.TrimSpace(role))
}

func validateOVHSharedUserSettings(cfg settings, provider string) error {
	if len(cfg.OVHSharedUsers) == 0 {
		if cfg.NoncurrentVersionDaysSet || cfg.AbortMultipartDaysSet {
			return errors.New("--noncurrent-version-expiration-days and --abort-incomplete-multipart-days only apply to buckets managed with --ovh-shared-user")
		}
		return nil
	}
	if provider != providerOVH {
		return errors.New("--ovh-shared-user and ovh_shared_users require --provider ovh")
	}
	switch {
	case cfg.DeleteBucket:
		return errors.New("use either --delete or --ovh-shared-user, not both")
	case cfg.OVHRotateCredentials:
		return errors.New("use either --ovh-rotate-credentials or --ovh-shared-user, not both")
	case cfg.OVHRepairPolicies:
		return errors.New("use either --ovh-repair-policies or --ovh-shared-user, not both")
	}
	for _, name := range sortedKeys(cfg.OVHSharedUsers) {
		if strings.TrimSpace(name) == "" {
			return errors.New("OVH shared user names must not be empty")
		}
		role := cfg.OVHSharedUsers[name]
		if _, ok := ovhSharedUserRoles[normalizeOVHSharedUserRole(role)]; !ok {
			return fmt.Errorf("OVH shared user %q has role %q; use mirror-writer, read-only or list-only", name, role)
		}
	}
	if cfg.NoncurrentVersionDays < 1 {
		return fmt.Errorf("--noncurrent-version-expiration-days must be at least 1, got %d", cfg.NoncurrentVersionDays)
	}
	if cfg.AbortMultipartDays < 1 {
		return fmt.Errorf("--abort-incomplete-multipart-days must be at least 1, got %d", cfg.AbortMultipartDays)
	}
	return nil
}

type ovhSharedBucketPlan struct {
	target           provisionTarget
	resource         resourceResult
	create           bool
	owner            *ovhUserDetail
	enableVersioning bool
	rules            []json.RawMessage
	putLifecycle     bool
}

type ovhSharedUserPlan struct {
	result       sharedUserResult
	user         *ovhUserDetail
	policy       string
	importPolicy bool
	createKey    bool
}

// Everything is read and checked before anything is written, so a run that refuses a bucket or a
// user changes nothing, and --dry-run reports exactly what the same run would do.
func reconcileOVHSharedUsers(ctx context.Context, cfg settings, targets []provisionTarget, result provisionResult) (provisionResult, error) {
	names := sortedKeys(cfg.OVHSharedUsers)
	buckets := make([]string, 0, len(targets))
	for _, target := range targets {
		buckets = append(buckets, target.Bucket)
	}
	for _, name := range names {
		if slices.Contains(buckets, strings.TrimSpace(name)) {
			return provisionResult{}, fmt.Errorf("OVH shared user %q has the same name as a bucket in this run; give the user a name no bucket uses", name)
		}
	}

	client, err := newOVHAPIClient(cfg)
	if err != nil {
		return provisionResult{}, err
	}
	endpoint := effectiveOVHS3Endpoint(cfg)

	users, err := listOVHUsers(ctx, client, cfg)
	if err != nil {
		return provisionResult{}, annotateOVHServiceNotFound(cfg, err)
	}

	sharedUsers := make(map[string]*ovhUserDetail, len(names))
	sharedIDs := make(map[int64]string, len(names))
	for _, name := range names {
		user, err := findOVHSharedUser(users, strings.TrimSpace(name))
		if err != nil {
			return provisionResult{}, err
		}
		sharedUsers[name] = user
		if user != nil {
			sharedIDs[user.ID] = name
		}
	}

	bucketPlans := make([]ovhSharedBucketPlan, 0, len(targets))
	for _, target := range targets {
		plan, err := planOVHSharedBucket(ctx, client, cfg, target, endpoint, users, sharedIDs)
		if err != nil {
			return provisionResult{}, err
		}
		bucketPlans = append(bucketPlans, plan)
	}
	userPlans := make([]ovhSharedUserPlan, 0, len(names))
	for _, name := range names {
		role := normalizeOVHSharedUserRole(cfg.OVHSharedUsers[name])
		plan, err := planOVHSharedUser(ctx, client, cfg, strings.TrimSpace(name), role, sharedUsers[name], buckets)
		if err != nil {
			return provisionResult{}, err
		}
		userPlans = append(userPlans, plan)
	}

	if !cfg.DryRun {
		for index := range bucketPlans {
			if err := applyOVHSharedBucketPlan(ctx, client, cfg, &bucketPlans[index]); err != nil {
				return provisionResult{}, err
			}
		}
		for index := range userPlans {
			if err := applyOVHSharedUserPlan(ctx, client, cfg, &userPlans[index]); err != nil {
				return provisionResult{}, err
			}
		}
		if err := createOVHSharedUserKeys(ctx, client, cfg, userPlans); err != nil {
			return provisionResult{}, err
		}
	}

	changed := false
	for _, plan := range bucketPlans {
		changed = changed || len(plan.resource.Changes) > 0
		result.Resources = append(result.Resources, plan.resource)
	}
	for _, plan := range userPlans {
		changed = changed || len(plan.result.Changes) > 0
		result.SharedUsers = append(result.SharedUsers, plan.result)
	}
	result.Changed = &changed
	return result, nil
}

func findOVHSharedUser(users []ovhUserDetail, name string) (*ovhUserDetail, error) {
	matches := liveOVHUsersDescribedAs(users, name)
	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d OVH Public Cloud users are described as %q; delete the duplicates so s3ctl knows which shared user to manage", len(matches), name)
	}
}

func liveOVHUsersDescribedAs(users []ovhUserDetail, description string) []ovhUserDetail {
	matches := make([]ovhUserDetail, 0)
	for _, user := range users {
		switch normalizeOVHUserStatus(user.Status) {
		case "deleted", "deleting":
			continue
		}
		if strings.TrimSpace(user.Description) == description {
			matches = append(matches, user)
		}
	}
	return matches
}

func planOVHSharedBucket(ctx context.Context, client ovhAPI, cfg settings, target provisionTarget, endpoint string, users []ovhUserDetail, sharedIDs map[int64]string) (ovhSharedBucketPlan, error) {
	plan := ovhSharedBucketPlan{
		target: target,
		resource: resourceResult{
			BucketName:        target.Bucket,
			Endpoint:          endpoint,
			Region:            cfg.Region,
			VersioningEnabled: true,
			Lifecycle: &lifecycleResult{
				NoncurrentVersionExpirationDays: cfg.NoncurrentVersionDays,
				AbortIncompleteMultipartDays:    cfg.AbortMultipartDays,
			},
		},
	}
	desired := desiredOVHLifecycleRules(cfg)

	container, err := getOVHContainer(ctx, client, cfg, target.Bucket)
	if err != nil {
		annotated := annotateOVHServiceNotFound(cfg, err)
		if !isOVHContainerNotFoundError(annotated) {
			return ovhSharedBucketPlan{}, fmt.Errorf("failed to look up OVH container %q: %w", target.Bucket, annotated)
		}
		return planNewOVHSharedBucket(ctx, client, cfg, plan, users, sharedIDs, desired)
	}

	owner, err := ovhSharedBucketOwner(ctx, client, cfg, target.Bucket, container.OwnerID, users, sharedIDs)
	if err != nil {
		return ovhSharedBucketPlan{}, err
	}
	plan.owner = &owner
	plan.resource.OwnerUserID = strconv.FormatInt(owner.ID, 10)
	plan.resource.EncryptionEnabled = container.Encryption != nil && container.Encryption.SSEAlgorithm == ovhStorageEncryptionAlgorithmAES256
	if ovhObjectLockOn(container.ObjectLock) {
		plan.resource.ObjectLockEnabled = true
		plan.resource.DefaultRetention = ovhRetentionResult(container.ObjectLock.Rule)
	} else if cfg.OVHObjectLock {
		plan.resource.Warnings = append(plan.resource.Warnings, fmt.Sprintf("bucket %s has no Object Lock, which OVHcloud only turns on when it creates a bucket, so it stays without it", target.Bucket))
	}

	plan.enableVersioning = container.Versioning == nil || !strings.EqualFold(strings.TrimSpace(container.Versioning.Status), ovhVersioningStatusEnabled)
	if plan.enableVersioning {
		plan.resource.Changes = append(plan.resource.Changes, "turn on versioning")
	}

	current, err := getOVHLifecycle(ctx, client, cfg, target.Bucket)
	if err != nil {
		return ovhSharedBucketPlan{}, err
	}
	rules, lifecycleChanges, err := mergeOVHLifecycleRules(target.Bucket, current.Rules, desired)
	if err != nil {
		return ovhSharedBucketPlan{}, err
	}
	plan.rules = rules
	plan.putLifecycle = len(lifecycleChanges) > 0
	plan.resource.Changes = append(plan.resource.Changes, lifecycleChanges...)
	return plan, nil
}

func planNewOVHSharedBucket(ctx context.Context, client ovhAPI, cfg settings, plan ovhSharedBucketPlan, users []ovhUserDetail, sharedIDs map[int64]string, desired []ovhLifecycleRule) (ovhSharedBucketPlan, error) {
	bucket := plan.target.Bucket
	owner, err := reusableOVHBucketOwner(ctx, client, cfg, bucket, users, sharedIDs)
	if err != nil {
		return ovhSharedBucketPlan{}, err
	}
	rules, lifecycleChanges, err := mergeOVHLifecycleRules(bucket, nil, desired)
	if err != nil {
		return ovhSharedBucketPlan{}, err
	}

	plan.create = true
	plan.owner = owner
	plan.rules = rules
	plan.resource.Created = true
	plan.resource.EncryptionEnabled = cfg.OVHEncryptData
	plan.resource.ObjectLockEnabled = cfg.OVHObjectLock
	creation := "create the bucket with versioning on"
	if cfg.OVHObjectLock {
		creation = "create the bucket with versioning and Object Lock on, and no default retention"
	}
	if owner != nil {
		plan.resource.OwnerUserID = strconv.FormatInt(owner.ID, 10)
		plan.resource.Changes = append(plan.resource.Changes, fmt.Sprintf("%s, owned by existing user %d", creation, owner.ID))
	} else {
		plan.resource.OwnerUserID = generatedOnApply
		plan.resource.Changes = append(plan.resource.Changes,
			fmt.Sprintf("create user %s to own the bucket, with no access key", bucket),
			creation,
		)
	}
	plan.resource.Changes = append(plan.resource.Changes, lifecycleChanges...)
	return plan, nil
}

func applyOVHSharedBucketPlan(ctx context.Context, client ovhAPI, cfg settings, plan *ovhSharedBucketPlan) error {
	bucket := plan.target.Bucket
	if plan.create {
		createdOwner := false
		if plan.owner == nil {
			user, err := createOVHUser(ctx, client, cfg, plan.target)
			if err != nil {
				return err
			}
			plan.owner = &user
			createdOwner = true
			plan.resource.OwnerUserID = strconv.FormatInt(user.ID, 10)
		}

		versioned := plan.target
		versioned.EnableVersioning = true
		if err := createOVHContainer(ctx, client, cfg, versioned, plan.owner.ID, &ovhLifecycleConfiguration{Rules: plan.rules}); err != nil {
			if createdOwner {
				return wrapCleanupError(err, cleanupOVHUser(ctx, client, cfg, plan.owner.ID))
			}
			return err
		}
		deleted, err := deleteOVHNewOwnerKeys(ctx, client, cfg, plan.owner.ID, bucket)
		if err != nil {
			cleanupErrs := []error{cleanupOVHContainer(ctx, client, cfg, bucket)}
			if createdOwner {
				cleanupErrs = append(cleanupErrs, cleanupOVHUser(ctx, client, cfg, plan.owner.ID))
			}
			return wrapCleanupError(err, errors.Join(cleanupErrs...))
		}
		for _, access := range deleted {
			plan.resource.Changes = append(plan.resource.Changes, ovhOwnerKeyDeletedChange(access))
		}
		return nil
	}

	if plan.enableVersioning {
		if err := enableOVHContainerVersioning(ctx, client, cfg, bucket); err != nil {
			return err
		}
	}
	if plan.putLifecycle {
		if err := putOVHLifecycle(ctx, client, cfg, bucket, plan.rules); err != nil {
			return err
		}
	}
	return nil
}

func ovhSharedBucketOwner(ctx context.Context, client ovhAPI, cfg settings, bucket string, ownerID int64, users []ovhUserDetail, sharedIDs map[int64]string) (ovhUserDetail, error) {
	if ownerID == 0 {
		return ovhUserDetail{}, fmt.Errorf("refusing to manage OVH bucket %q because OVHcloud reports no owner user for it", bucket)
	}
	if name, ok := sharedIDs[ownerID]; ok {
		return ovhUserDetail{}, fmt.Errorf("refusing to manage OVH bucket %q because shared user %q owns it, and a bucket's owner isn't held to its policy", bucket, name)
	}

	owner, found := ovhUserByID(users, ownerID)
	if !found {
		var err error
		owner, err = getOVHUser(ctx, client, cfg, ownerID)
		if err != nil {
			return ovhUserDetail{}, fmt.Errorf("failed to look up OVH owner user %d for bucket %q: %w", ownerID, bucket, err)
		}
	}
	if !ovhUserMatchesBucket(owner, bucket) {
		return ovhUserDetail{}, fmt.Errorf("refusing to manage OVH bucket %q because owner user %d does not look bucket-dedicated; expected user description or username to match the bucket name", bucket, ownerID)
	}
	return owner, nil
}

func ovhUserByID(users []ovhUserDetail, id int64) (ovhUserDetail, bool) {
	for _, user := range users {
		if user.ID == id {
			return user, true
		}
	}
	return ovhUserDetail{}, false
}

// A user left behind by an earlier run that failed after creating it can own the new bucket, but
// only while it has no access key: a key made for an older bucket of the same name must not
// inherit the owner's full control of this one.
func reusableOVHBucketOwner(ctx context.Context, client ovhAPI, cfg settings, bucket string, users []ovhUserDetail, sharedIDs map[int64]string) (*ovhUserDetail, error) {
	matches := liveOVHUsersDescribedAs(users, bucket)
	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
	default:
		return nil, fmt.Errorf("bucket %q doesn't exist, but %d OVH Public Cloud users are described as %q; delete the stale users first", bucket, len(matches), bucket)
	}

	owner := matches[0]
	if name, ok := sharedIDs[owner.ID]; ok {
		return nil, fmt.Errorf("bucket %q doesn't exist, and the user described as %q is shared user %q; rename one of them", bucket, bucket, name)
	}
	credentials, err := listOVHS3CredentialsFor(ctx, client, cfg, owner.ID, fmt.Sprintf("bucket %q", bucket))
	if err != nil {
		return nil, err
	}
	if len(credentials) > 0 {
		return nil, fmt.Errorf("bucket %q doesn't exist, but OVH user %d is described as %q and has %d access key(s); delete that user or its keys before s3ctl creates the bucket", bucket, owner.ID, bucket, len(credentials))
	}
	return &owner, nil
}

func planOVHSharedUser(ctx context.Context, client ovhAPI, cfg settings, name, role string, user *ovhUserDetail, buckets []string) (ovhSharedUserPlan, error) {
	plan := ovhSharedUserPlan{result: sharedUserResult{Name: name, Role: role}}
	purpose := fmt.Sprintf("shared user %q", name)

	if user == nil {
		desired := sortedUniqueStrings(buckets)
		policy, err := buildCheckedOVHSharedUserPolicy(role, desired, purpose)
		if err != nil {
			return ovhSharedUserPlan{}, err
		}
		plan.policy = policy
		plan.importPolicy = true
		plan.createKey = true
		plan.result.Created = true
		plan.result.UserID = generatedOnApply
		plan.result.Buckets = desired
		plan.result.BucketsAdded = desired
		plan.result.Policy = json.RawMessage(policy)
		plan.result.Changes = []string{
			"create the user",
			fmt.Sprintf("give it a %s policy for %s", role, countBuckets(len(desired))),
			"create an access key",
		}
		plan.result.AccessKeyID = generatedOnApply
		plan.result.SecretAccessKey = generatedOnApply
		return plan, nil
	}

	ready, err := waitForOVHUserReady(ctx, client, cfg, *user)
	if err != nil {
		return ovhSharedUserPlan{}, fmt.Errorf("failed waiting for OVH user %d (%s) to become ready: %w", user.ID, purpose, err)
	}
	plan.user = &ready
	plan.result.UserID = strconv.FormatInt(ready.ID, 10)

	raw, err := getOVHUserS3Policy(ctx, client, cfg, ready.ID, purpose)
	if err != nil {
		return ovhSharedUserPlan{}, err
	}
	current, err := parseOVHSharedUserPolicy(raw)
	if err != nil {
		return ovhSharedUserPlan{}, fmt.Errorf("refusing to change the policy of %s (OVH user %d): %w", purpose, ready.ID, err)
	}
	if current.role != "" && current.role != role {
		return ovhSharedUserPlan{}, fmt.Errorf("refusing to change %s (OVH user %d) from %s to %s; change it by hand if that's intended", purpose, ready.ID, current.role, role)
	}

	desired := sortedUniqueStrings(append(append([]string{}, current.buckets...), buckets...))
	added := missingStrings(sortedUniqueStrings(buckets), current.buckets)
	policy, err := buildCheckedOVHSharedUserPolicy(role, desired, purpose)
	if err != nil {
		return ovhSharedUserPlan{}, err
	}
	plan.policy = policy
	plan.result.Buckets = desired
	plan.result.BucketsAdded = added
	plan.result.Policy = json.RawMessage(policy)

	plan.importPolicy = !current.exists || !ovhPolicyMatches(current.statements, policy)
	switch {
	case !plan.importPolicy:
	case !current.exists:
		plan.result.Changes = append(plan.result.Changes, fmt.Sprintf("give it a %s policy for %s", role, countBuckets(len(desired))))
	case len(added) > 0:
		plan.result.Changes = append(plan.result.Changes, fmt.Sprintf("add %s to its policy: %s", countBuckets(len(added)), strings.Join(added, ", ")))
	default:
		plan.result.Changes = append(plan.result.Changes, fmt.Sprintf("rewrite its policy to the %s statements s3ctl writes", role))
	}

	credentials, err := listOVHS3CredentialsFor(ctx, client, cfg, ready.ID, purpose)
	if err != nil {
		return ovhSharedUserPlan{}, err
	}
	if len(credentials) == 0 {
		plan.createKey = true
		plan.result.Changes = append(plan.result.Changes, "create an access key")
		plan.result.AccessKeyID = generatedOnApply
		plan.result.SecretAccessKey = generatedOnApply
	}
	return plan, nil
}

func applyOVHSharedUserPlan(ctx context.Context, client ovhAPI, cfg settings, plan *ovhSharedUserPlan) error {
	name := plan.result.Name
	purpose := fmt.Sprintf("shared user %q", name)

	createdUser := false
	if plan.user == nil {
		created, err := createOVHUserWithDescription(ctx, client, cfg, name, purpose)
		if err != nil {
			return err
		}
		plan.user = &created
		createdUser = true
		plan.result.UserID = strconv.FormatInt(created.ID, 10)
	}

	if plan.importPolicy {
		if err := importOVHUserS3Policy(ctx, client, cfg, plan.user.ID, plan.policy, purpose); err != nil {
			if createdUser {
				return wrapCleanupError(err, cleanupOVHUser(ctx, client, cfg, plan.user.ID))
			}
			return err
		}
	}
	return nil
}

// Keys are created last, after every other change has gone through, and a failure deletes the
// ones this run created: a secret that's never printed can't be shown again, and the next run
// only creates a key for a user that has none.
func createOVHSharedUserKeys(ctx context.Context, client ovhAPI, cfg settings, plans []ovhSharedUserPlan) error {
	type createdKey struct {
		userID int64
		access string
	}
	created := make([]createdKey, 0, len(plans))
	for index := range plans {
		plan := &plans[index]
		if !plan.createKey {
			continue
		}
		credentials, err := createOVHS3CredentialsFor(ctx, client, cfg, plan.user.ID, fmt.Sprintf("shared user %q", plan.result.Name))
		if err != nil {
			cleanupErrs := make([]error, 0, len(created))
			for _, key := range created {
				cleanupErrs = append(cleanupErrs, cleanupOVHS3Credentials(ctx, client, cfg, key.userID, key.access))
			}
			return wrapCleanupError(err, errors.Join(cleanupErrs...))
		}
		created = append(created, createdKey{userID: plan.user.ID, access: credentials.Access})
		plan.result.AccessKeyID = credentials.Access
		plan.result.SecretAccessKey = credentials.Secret
	}
	return nil
}

func buildCheckedOVHSharedUserPolicy(role string, buckets []string, purpose string) (string, error) {
	policy, err := buildOVHSharedUserPolicy(role, buckets)
	if err != nil {
		return "", err
	}
	if err := checkOVHUserPolicyActions(policy, purpose); err != nil {
		return "", err
	}
	return policy, nil
}

func buildOVHSharedUserPolicy(role string, buckets []string) (string, error) {
	if len(buckets) == 0 {
		return "", errors.New("a shared user policy needs at least one bucket")
	}

	var allowed, resources []string
	switch role {
	case ovhSharedRoleMirrorWriter:
		allowed = ovhMirrorWriterActions
		resources = ovhBucketARNs(buckets)
	case ovhSharedRoleReadOnly:
		allowed = ovhReadOnlyActions
		resources = ovhBucketARNs(buckets)
	case ovhSharedRoleListOnly:
		allowed = ovhListOnlyActions
		for _, bucket := range buckets {
			resources = append(resources, "arn:aws:s3:::"+bucket)
		}
	default:
		return "", fmt.Errorf("unsupported OVH shared user role %q", role)
	}

	denied := deniedOVHUserS3Actions(allowed)
	document := ovhUserS3PolicyDocument{Statement: []ovhUserS3PolicyStatement{
		{
			Sid:      "DenyListAllMyBuckets",
			Effect:   "Deny",
			Action:   []string{"s3:ListAllMyBuckets"},
			Resource: []string{"*"},
		},
		{
			Sid:      ovhSharedUserAllowSids[role],
			Effect:   "Allow",
			Action:   append([]string{}, allowed...),
			Resource: resources,
		},
		{
			Sid:      "DenyOtherActions",
			Effect:   "Deny",
			Action:   denied,
			Resource: []string{"*"},
		},
	}}
	encoded, err := json.Marshal(document)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func parseOVHSharedUserPolicy(raw string) (ovhSharedUserPolicy, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" || trimmed == "{}" {
		return ovhSharedUserPolicy{}, nil
	}

	var document ovhExistingPolicyDocument
	if err := json.Unmarshal([]byte(trimmed), &document); err != nil {
		return ovhSharedUserPolicy{}, fmt.Errorf("its current policy isn't a policy document s3ctl can read: %w", err)
	}
	if len(document.Statement) == 0 {
		return ovhSharedUserPolicy{}, nil
	}

	policy := ovhSharedUserPolicy{exists: true, statements: document.Statement}
	for _, statement := range document.Statement {
		if statement.Effect != "Allow" {
			continue
		}
		for role, sid := range ovhSharedUserAllowSids {
			if statement.Sid != sid {
				continue
			}
			if policy.role != "" {
				return ovhSharedUserPolicy{}, errors.New("its current policy has more than one shared-user allow statement")
			}
			policy.role = role
			policy.buckets = bucketsFromARNs(statement.Resource)
		}
	}
	if policy.role == "" {
		return ovhSharedUserPolicy{}, errors.New("its current policy wasn't written by s3ctl for a shared user")
	}
	return policy, nil
}

func bucketsFromARNs(resources []string) []string {
	buckets := make([]string, 0, len(resources))
	for _, resource := range resources {
		name, ok := strings.CutPrefix(strings.TrimSpace(resource), "arn:aws:s3:::")
		if !ok || name == "" || strings.Contains(name, "/") {
			continue
		}
		buckets = append(buckets, name)
	}
	return sortedUniqueStrings(buckets)
}

// OVHcloud may hand a policy back reformatted, so policies are compared statement by statement
// with their actions and resources sorted, never byte for byte.
func ovhPolicyMatches(current []ovhExistingPolicyStatement, desiredPolicy string) bool {
	var desired ovhExistingPolicyDocument
	if err := json.Unmarshal([]byte(desiredPolicy), &desired); err != nil {
		return false
	}
	return reflect.DeepEqual(normalizedOVHPolicyStatements(current), normalizedOVHPolicyStatements(desired.Statement))
}

func normalizedOVHPolicyStatements(statements []ovhExistingPolicyStatement) []string {
	normalized := make([]string, 0, len(statements))
	for _, statement := range statements {
		if len(statement.NotAction) > 0 || len(statement.NotResource) > 0 || len(statement.Principal) > 0 || len(statement.Condition) > 0 {
			normalized = append(normalized, "unsupported:"+statement.Sid)
			continue
		}
		actions := sortedUniqueStrings(statement.Action)
		resources := sortedUniqueStrings(statement.Resource)
		normalized = append(normalized, strings.Join([]string{
			statement.Sid,
			statement.Effect,
			strings.Join(actions, ","),
			strings.Join(resources, ","),
		}, "|"))
	}
	sort.Strings(normalized)
	return normalized
}

func desiredOVHLifecycleRules(cfg settings) []ovhLifecycleRule {
	return []ovhLifecycleRule{
		{
			ID:     ovhLifecycleRuleNoncurrentVersions,
			Status: ovhLifecycleStatusEnabled,
			Filter: &ovhLifecycleRuleFilter{},
			NoncurrentVersionExpiration: &ovhLifecycleNoncurrentVersionExpiration{
				NoncurrentDays: int64(cfg.NoncurrentVersionDays),
			},
		},
		{
			ID:     ovhLifecycleRuleIncompleteUploads,
			Status: ovhLifecycleStatusEnabled,
			Filter: &ovhLifecycleRuleFilter{},
			AbortIncompleteMultipartUpload: &ovhLifecycleAbortIncompleteMultipartUpload{
				DaysAfterInitiation: int64(cfg.AbortMultipartDays),
			},
		},
	}
}

// Rules s3ctl didn't write are kept exactly as OVHcloud returned them; only rules with s3ctl's own
// IDs are added or corrected.
func mergeOVHLifecycleRules(bucket string, existing []json.RawMessage, desired []ovhLifecycleRule) ([]json.RawMessage, []string, error) {
	wanted := make(map[string]ovhLifecycleRule, len(desired))
	for _, rule := range desired {
		wanted[rule.ID] = rule
	}

	merged := make([]json.RawMessage, 0, len(existing)+len(desired))
	changes := make([]string, 0)
	handled := make(map[string]bool, len(desired))
	for _, raw := range existing {
		var rule ovhLifecycleRule
		if err := json.Unmarshal(raw, &rule); err != nil {
			return nil, nil, fmt.Errorf("failed to read a lifecycle rule on OVH bucket %q: %w", bucket, err)
		}
		want, ours := wanted[rule.ID]
		if !ours {
			merged = append(merged, raw)
			continue
		}
		if handled[rule.ID] {
			changes = append(changes, fmt.Sprintf("remove a duplicate of lifecycle rule %s", rule.ID))
			continue
		}
		handled[rule.ID] = true
		if ovhLifecycleRuleSatisfies(rule, want) {
			merged = append(merged, raw)
			continue
		}
		encoded, err := json.Marshal(want)
		if err != nil {
			return nil, nil, err
		}
		merged = append(merged, encoded)
		changes = append(changes, fmt.Sprintf("update lifecycle rule %s: %s", want.ID, describeOVHLifecycleRule(want)))
	}

	for _, want := range desired {
		if handled[want.ID] {
			continue
		}
		encoded, err := json.Marshal(want)
		if err != nil {
			return nil, nil, err
		}
		merged = append(merged, encoded)
		changes = append(changes, fmt.Sprintf("add lifecycle rule %s: %s", want.ID, describeOVHLifecycleRule(want)))
	}
	return merged, changes, nil
}

func ovhLifecycleRuleSatisfies(existing, want ovhLifecycleRule) bool {
	if existing.ID != want.ID || !strings.EqualFold(strings.TrimSpace(existing.Status), ovhLifecycleStatusEnabled) {
		return false
	}
	if filter := existing.Filter; filter != nil {
		if strings.TrimSpace(filter.Prefix) != "" || len(filter.Tags) > 0 || filter.ObjectSizeGreaterThan != 0 || filter.ObjectSizeLessThan != 0 {
			return false
		}
	}
	if expiration := existing.Expiration; expiration != nil {
		if expiration.Date != "" || expiration.Days != 0 || expiration.ExpiredObjectDeleteMarker {
			return false
		}
	}
	if len(existing.Transitions) > 0 || len(existing.NoncurrentVersionTransitions) > 0 {
		return false
	}
	return noncurrentDays(existing) == noncurrentDays(want) &&
		newerNoncurrentVersions(existing) == newerNoncurrentVersions(want) &&
		abortDays(existing) == abortDays(want)
}

func noncurrentDays(rule ovhLifecycleRule) int64 {
	if rule.NoncurrentVersionExpiration == nil {
		return 0
	}
	return rule.NoncurrentVersionExpiration.NoncurrentDays
}

func newerNoncurrentVersions(rule ovhLifecycleRule) int64 {
	if rule.NoncurrentVersionExpiration == nil {
		return 0
	}
	return rule.NoncurrentVersionExpiration.NewerNoncurrentVersions
}

func abortDays(rule ovhLifecycleRule) int64 {
	if rule.AbortIncompleteMultipartUpload == nil {
		return 0
	}
	return rule.AbortIncompleteMultipartUpload.DaysAfterInitiation
}

func describeOVHLifecycleRule(rule ovhLifecycleRule) string {
	switch {
	case rule.NoncurrentVersionExpiration != nil:
		return fmt.Sprintf("noncurrent versions expire after %s", countDays(noncurrentDays(rule)))
	case rule.AbortIncompleteMultipartUpload != nil:
		return fmt.Sprintf("incomplete multipart uploads abort after %s", countDays(abortDays(rule)))
	default:
		return "s3ctl lifecycle rule"
	}
}

func getOVHLifecycle(ctx context.Context, client ovhAPI, cfg settings, bucket string) (ovhLifecycleConfiguration, error) {
	var lifecycle ovhLifecycleConfiguration
	if err := client.GetWithContext(ctx, ovhRegionStoragePath(cfg, bucket, "lifecycle"), &lifecycle); err != nil {
		if isOVHContainerNotFoundError(err) {
			return ovhLifecycleConfiguration{}, nil
		}
		return ovhLifecycleConfiguration{}, fmt.Errorf("failed to read the lifecycle rules of OVH bucket %q: %w", bucket, err)
	}
	return lifecycle, nil
}

func putOVHLifecycle(ctx context.Context, client ovhAPI, cfg settings, bucket string, rules []json.RawMessage) error {
	body := ovhLifecycleConfiguration{Rules: rules}
	if err := client.PutWithContext(ctx, ovhRegionStoragePath(cfg, bucket, "lifecycle"), body, nil); err != nil {
		return fmt.Errorf("failed to set the lifecycle rules of OVH bucket %q: %w", bucket, err)
	}
	return nil
}

func enableOVHContainerVersioning(ctx context.Context, client ovhAPI, cfg settings, bucket string) error {
	body := ovhStorageContainerUpdate{Versioning: &ovhStorageVersioningObject{Status: ovhVersioningStatusEnabled}}
	if err := client.PutWithContext(ctx, ovhRegionStoragePath(cfg, bucket), body, nil); err != nil {
		return fmt.Errorf("failed to turn on versioning for OVH bucket %q: %w", bucket, err)
	}
	return nil
}

func getOVHUserS3Policy(ctx context.Context, client ovhAPI, cfg settings, userID int64, purpose string) (string, error) {
	var policy ovhUserS3PolicyUpdate
	if err := client.GetWithContext(ctx, ovhProjectPath(cfg, "user", strconv.FormatInt(userID, 10), "policy"), &policy); err != nil {
		if isOVHContainerNotFoundError(err) {
			return "", nil
		}
		return "", fmt.Errorf("failed to read the S3 policy of OVH user %d (%s): %w", userID, purpose, err)
	}
	return policy.Policy, nil
}

func importOVHUserS3Policy(ctx context.Context, client ovhAPI, cfg settings, userID int64, policy, purpose string) error {
	body := ovhUserS3PolicyUpdate{Policy: policy}
	if err := client.PostWithContext(ctx, ovhProjectPath(cfg, "user", strconv.FormatInt(userID, 10), "policy"), body, nil); err != nil {
		return fmt.Errorf("failed to import the S3 policy of OVH user %d (%s): %w", userID, purpose, err)
	}
	return nil
}

func sortedUniqueStrings(values []string) []string {
	unique := dedupeStringsPreserveOrder(values)
	sort.Strings(unique)
	return unique
}

func missingStrings(values, present []string) []string {
	missing := make([]string, 0)
	for _, value := range values {
		if !slices.Contains(present, value) {
			missing = append(missing, value)
		}
	}
	return missing
}

func countBuckets(count int) string {
	if count == 1 {
		return "1 bucket"
	}
	return fmt.Sprintf("%d buckets", count)
}

func countDays(count int64) string {
	if count == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", count)
}
