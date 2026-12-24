package cli

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// The actions OVHcloud's user policy schema accepts, besides wildcards. It answers 400 to a
// policy that names any other, so s3ctl checks every policy against this list before it writes.
var ovhUserPolicyActions = []string{
	"s3:AbortMultipartUpload",
	"s3:BypassGovernanceRetention",
	"s3:CreateBucket",
	"s3:DeleteBucket",
	"s3:DeleteBucketTagging",
	"s3:DeleteBucketWebsite",
	"s3:DeleteIntelligentTieringConfiguration",
	"s3:DeleteObject",
	"s3:DeleteObjectTagging",
	"s3:GetBucketAcl",
	"s3:GetBucketCORS",
	"s3:GetBucketLocation",
	"s3:GetBucketLogging",
	"s3:GetBucketObjectLockConfiguration",
	"s3:GetBucketTagging",
	"s3:GetBucketVersioning",
	"s3:GetBucketWebsite",
	"s3:GetEncryptionConfiguration",
	"s3:GetIntelligentTieringConfiguration",
	"s3:GetLifecycleConfiguration",
	"s3:GetObject",
	"s3:GetObjectAcl",
	"s3:GetObjectAttributes",
	"s3:GetObjectLegalHold",
	"s3:GetObjectRetention",
	"s3:GetObjectTagging",
	"s3:GetReplicationConfiguration",
	"s3:ListAllMyBuckets",
	"s3:ListBucket",
	"s3:ListBucketMultipartUploads",
	"s3:ListBucketVersions",
	"s3:ListMultipartUploadParts",
	"s3:PutBucketAcl",
	"s3:PutBucketCORS",
	"s3:PutBucketLogging",
	"s3:PutBucketObjectLockConfiguration",
	"s3:PutBucketTagging",
	"s3:PutBucketVersioning",
	"s3:PutBucketWebsite",
	"s3:PutEncryptionConfiguration",
	"s3:PutIntelligentTieringConfiguration",
	"s3:PutLifecycleConfiguration",
	"s3:PutObject",
	"s3:PutObjectAcl",
	"s3:PutObjectLegalHold",
	"s3:PutObjectRetention",
	"s3:PutObjectTagging",
	"s3:PutReplicationConfiguration",
	"s3:RestoreObject",
}

const ovhUserPolicyWildcardMaxLength = 256

func ovhUserPolicyActionAccepted(action string) bool {
	if slices.Contains(ovhUserPolicyActions, action) {
		return true
	}
	return strings.HasPrefix(action, "s3:") && strings.HasSuffix(action, "*") && len(action) <= ovhUserPolicyWildcardMaxLength
}

func checkOVHUserPolicyActions(policy, purpose string) error {
	var document ovhUserS3PolicyDocument
	if err := json.Unmarshal([]byte(policy), &document); err != nil {
		return fmt.Errorf("failed to read the S3 policy s3ctl built for %s: %w", purpose, err)
	}
	refused := make([]string, 0)
	for _, statement := range document.Statement {
		for _, action := range statement.Action {
			if !ovhUserPolicyActionAccepted(action) && !slices.Contains(refused, action) {
				refused = append(refused, action)
			}
		}
	}
	if len(refused) > 0 {
		return fmt.Errorf("refusing to give %s an S3 policy OVHcloud would reject: its user policies don't accept %s", purpose, strings.Join(refused, ", "))
	}
	return nil
}

// Every OVH mode except shared users imports the same per-bucket user policy, so it's checked for
// each bucket before the first write.
func checkOVHBucketUserPolicies(cfg settings, targets []provisionTarget) error {
	role := normalizeOVHStoragePolicyRole(cfg.OVHStoragePolicyRole)
	for _, target := range targets {
		policy, err := buildOVHUserS3Policy(target.Bucket, role, otherOVHTargetBuckets(targets, target.Bucket))
		if err != nil {
			return err
		}
		if err := checkOVHUserPolicyActions(policy, fmt.Sprintf("the user of bucket %q", target.Bucket)); err != nil {
			return err
		}
	}
	return nil
}
