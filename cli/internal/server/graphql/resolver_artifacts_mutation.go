package graphql

import (
	"context"

	"github.com/vektah/gqlparser/v2/gqlerror"
)

// ArtifactRegenerate is the resolver for the artifactRegenerate mutation.
//
// It still checks that the artifact exists and has generator metadata.
// Regeneration itself is not in the active product, so a matching artifact
// returns NOT_IN_ACTIVE_PRODUCT and writes no record.
func (r *mutationResolver) ArtifactRegenerate(ctx context.Context, artifactID string) (*ArtifactRegenerateResult, error) {
	if r.workingDir(ctx) == "" {
		return nil, &gqlerror.Error{
			Message:    "working directory not configured",
			Extensions: map[string]any{"code": "NOT_CONFIGURED"},
		}
	}

	// Resolve the artifact across all known projects so the mutation works
	// even when the caller passed only the artifact ID. We re-use the same
	// collection logic used by the Artifact and Artifacts resolvers.
	artifact, err := findArtifactByID(r.Resolver, artifactID)
	if err != nil {
		return nil, err
	}
	if artifact == nil {
		return nil, &gqlerror.Error{
			Message:    "artifact not found",
			Extensions: map[string]any{"code": "ARTIFACT_NOT_FOUND"},
		}
	}
	if artifact.GeneratedBy == nil {
		return nil, &gqlerror.Error{
			Message: "artifact has no generator metadata; nothing to regenerate",
			Extensions: map[string]any{
				"code": "NO_GENERATOR_METADATA",
			},
		}
	}

	return nil, &gqlerror.Error{
		Message:    "artifactRegenerate is not in the active product",
		Extensions: map[string]any{"code": "NOT_IN_ACTIVE_PRODUCT"},
	}
}

// findArtifactByID locates an artifact across the resolver's projects by ID.
// Falls back to scanning the resolver working directory when no project state
// is configured. Returns (nil, nil) when no artifact matches.
func findArtifactByID(r *Resolver, id string) (*Artifact, error) {
	roots := []string{}
	if r.State != nil {
		for _, p := range r.State.GetProjectSnapshots(false) {
			if p.Path != "" {
				roots = append(roots, p.Path)
			}
		}
	}
	// findArtifactByID has no ctx; fall back to the resolver's startup
	// WorkingDir for the unscoped no-State case. The State-based path above
	// remains the primary lookup, so this only matters when no projects
	// are registered.
	if len(roots) == 0 && r.WorkingDir != "" {
		roots = append(roots, r.WorkingDir)
	}
	for _, root := range roots {
		artifacts, err := collectArtifacts(root)
		if err != nil {
			continue
		}
		for _, a := range artifacts {
			if a.ID == id {
				return a, nil
			}
		}
	}
	return nil, nil
}
