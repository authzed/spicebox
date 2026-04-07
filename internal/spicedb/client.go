package spicedb

import (
	"context"
	"fmt"

	pb "github.com/authzed/authzed-go/proto/authzed/api/v1"
	authzed "github.com/authzed/authzed-go/v1"
	"github.com/authzed/spicebox/internal/debuglog"
	"google.golang.org/protobuf/types/known/structpb"
)

// SessionSubject is the standard subject for all permission checks.
const SessionSubject = "current"

// Relationship represents a single SpiceDB relationship to write.
// By default, the subject is session:current. Set SubjectType and SubjectID
// to override (e.g., for rule→resource linkage).
type Relationship struct {
	ResourceType  string
	ResourceID    string
	Relation      string
	CaveatName    string
	CaveatContext map[string]string

	// Custom subject (overrides the default session:current).
	SubjectType string
	SubjectID   string
}

// WriteRelationships writes a batch of relationships to SpiceDB.
func WriteRelationships(ctx context.Context, client *authzed.Client, rels []Relationship) error {
	debuglog.Printf("WriteRelationships: writing %d relationships", len(rels))
	updates := make([]*pb.RelationshipUpdate, 0, len(rels))
	for _, r := range rels {
		subjectType := "session"
		subjectID := SessionSubject
		if r.SubjectType != "" {
			subjectType = r.SubjectType
			subjectID = r.SubjectID
		}

		debuglog.LogRelationship(r.ResourceType, r.ResourceID, r.Relation, subjectType, subjectID, r.CaveatName, r.CaveatContext)

		rel := &pb.Relationship{
			Resource: &pb.ObjectReference{
				ObjectType: r.ResourceType,
				ObjectId:   r.ResourceID,
			},
			Relation: r.Relation,
			Subject: &pb.SubjectReference{
				Object: &pb.ObjectReference{
					ObjectType: subjectType,
					ObjectId:   subjectID,
				},
			},
		}

		if r.CaveatName != "" {
			caveatCtx, err := structpb.NewStruct(toMapInterface(r.CaveatContext))
			if err != nil {
				return fmt.Errorf("build caveat context: %w", err)
			}
			rel.OptionalCaveat = &pb.ContextualizedCaveat{
				CaveatName: r.CaveatName,
				Context:    caveatCtx,
			}
		}

		updates = append(updates, &pb.RelationshipUpdate{
			Operation:    pb.RelationshipUpdate_OPERATION_TOUCH,
			Relationship: rel,
		})
	}

	_, err := client.WriteRelationships(ctx, &pb.WriteRelationshipsRequest{
		Updates: updates,
	})
	if err != nil {
		return fmt.Errorf("write relationships: %w", err)
	}
	return nil
}

// CheckResult represents the outcome of a permission check.
type CheckResult struct {
	Allowed bool
	Reason  string
}

// CheckPermission checks whether the current session has a permission on a resource,
// optionally with caveat context.
func CheckPermission(ctx context.Context, client *authzed.Client, resourceType, resourceID, permission string, caveatContext map[string]string) (CheckResult, error) {
	req := &pb.CheckPermissionRequest{
		Resource: &pb.ObjectReference{
			ObjectType: resourceType,
			ObjectId:   resourceID,
		},
		Permission: permission,
		Subject: &pb.SubjectReference{
			Object: &pb.ObjectReference{
				ObjectType: "session",
				ObjectId:   SessionSubject,
			},
		},
		Consistency: &pb.Consistency{
			Requirement: &pb.Consistency_FullyConsistent{FullyConsistent: true},
		},
	}

	if len(caveatContext) > 0 {
		cavCtx, err := structpb.NewStruct(toMapInterface(caveatContext))
		if err != nil {
			return CheckResult{}, fmt.Errorf("build caveat context: %w", err)
		}
		req.Context = cavCtx
	}

	debuglog.Printf("CheckPermission: %s:%s#%s caveat=%v", resourceType, resourceID, permission, caveatContext)

	resp, err := client.CheckPermission(ctx, req)
	if err != nil {
		debuglog.Printf("CheckPermission ERROR: %v", err)
		return CheckResult{}, fmt.Errorf("check permission: %w", err)
	}

	var result CheckResult
	switch resp.Permissionship {
	case pb.CheckPermissionResponse_PERMISSIONSHIP_HAS_PERMISSION:
		result = CheckResult{Allowed: true, Reason: "permission granted"}
	case pb.CheckPermissionResponse_PERMISSIONSHIP_CONDITIONAL_PERMISSION:
		result = CheckResult{Allowed: false, Reason: "conditional permission (missing caveat context)"}
	default:
		result = CheckResult{Allowed: false, Reason: "no permission"}
	}
	debuglog.Printf("CheckPermission RESULT: allowed=%v reason=%q", result.Allowed, result.Reason)
	return result, nil
}

func toMapInterface(m map[string]string) map[string]any {
	result := make(map[string]any, len(m))
	for k, v := range m {
		result[k] = v
	}
	return result
}
