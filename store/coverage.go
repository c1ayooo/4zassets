package store

import (
	"fmt"
	"strings"
)

// CoverageState is the three-state coverage verdict for one asset within one
// project's membership.
type CoverageState string

const (
	CoverageTested   CoverageState = "tested"
	CoverageUntested CoverageState = "untested"
	CoverageOutside  CoverageState = "outside"
)

// AssetCoverage pairs one asset with its coverage state. It exists only for
// members of the project in question — outside assets are counted, not
// listed.
type AssetCoverage struct {
	AssetID int64
	State   CoverageState
}

// Coverage is the coverage accounting for one project: the three counts plus
// each member asset's state.
type Coverage struct {
	Tested   int64
	Untested int64
	Outside  int64
	Assets   []AssetCoverage
}

// hostTypes are the assets whose direct child service counts toward their
// own tested state; endpoints and apps reach tested through their owning
// service instead.
const hostTypes = "('root_domain','subdomain','ip')"

// testedSQL is the single source of truth for the tested judgment, shared by
// Coverage() and the query executor's coverage field. :p is the project id
// placeholder; callers append the bind parameter once per occurrence.
//
// An asset is tested within a project when:
//   - it carries an active source from that project itself, or
//   - it is a host (root domain, subdomain, IP) whose direct child service
//     carries an active source from that project, or
//   - it is an endpoint or app whose owning service carries an active source
//     from that project.
//
// A root domain is NOT tested because a subdomain was tested: the传递 runs
// host→service only, never parent→child between hosts.
func testedSQL(projectID string, args *[]any) string {
	bind := func() string {
		*args = append(*args, projectID)
		return "?"
	}
	own := "(EXISTS(SELECT 1 FROM sources s WHERE s.asset_id=a.id AND s.status='active' AND s.project_id=" + bind() + "))"
	directService := "(a.type IN " + hostTypes + " AND EXISTS(SELECT 1 FROM sources s JOIN assets c ON c.id=s.asset_id WHERE c.parent_id=a.id AND c.type='service' AND s.status='active' AND s.project_id=" + bind() + "))"
	owningService := "(a.type IN ('endpoint','app') AND EXISTS(SELECT 1 FROM sources s JOIN assets p ON p.id=a.parent_id WHERE s.asset_id=p.id AND s.status='active' AND s.project_id=" + bind() + "))"
	return "(" + own + " OR " + directService + " OR " + owningService + ")"
}

// Coverage computes the three states for one project: member assets with an
// active source (their own, a direct child service's, or their owning
// service's — see testedSQL) are tested, members without one are untested,
// and assets outside the membership are only counted. The listing covers
// members only; an unscoped library-wide sweep was the old behaviour and is
// gone.
func (s *Store) Coverage(projectID string) (Coverage, error) {
	if strings.TrimSpace(projectID) == "" {
		return Coverage{}, fmt.Errorf("projectID 为空：覆盖度按项目算，需要一个项目编号（如 p1）")
	}
	// The predicate appends bind parameters in its own order; for Coverage
	// the same fragment is evaluated once per row against one project, so it
	// is built once with its three binds and reused.
	var args []any
	tested := testedSQL(projectID, &args)
	rows, err := s.db.Query(`SELECT a.id,
			EXISTS(SELECT 1 FROM members m WHERE m.asset_id=a.id AND m.project_id=?),
			`+tested+`
		FROM assets a ORDER BY a.id`, append([]any{projectID}, args...)...)
	if err != nil {
		return Coverage{}, err
	}
	defer rows.Close()
	out := Coverage{}
	for rows.Next() {
		var id int64
		var member, isTested bool
		if err := rows.Scan(&id, &member, &isTested); err != nil {
			return Coverage{}, err
		}
		if !member {
			out.Outside++
			continue
		}
		if isTested {
			out.Tested++
			out.Assets = append(out.Assets, AssetCoverage{AssetID: id, State: CoverageTested})
		} else {
			out.Untested++
			out.Assets = append(out.Assets, AssetCoverage{AssetID: id, State: CoverageUntested})
		}
	}
	return out, rows.Err()
}
