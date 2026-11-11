# Local management authorization verification

Snapshot: 12 November 2026. Source and tests: `003151e` on `feature/platform-foundation`. The test uses real SQLite, a loopback HTTP server, local sign-ins and synthetic accounts; the server and temporary database are cleaned up. It exercises management routes described in the [permission matrix](permission-matrix.md), not the complete message and protocol security matrix.

`TestLocalManagementAPIsEnforceProjectAndGroupBoundaries` **passed** with a system administrator, a project-A viewer, a project-B developer, a project-A administrator, a group-only user and a user outside the group. It verifies:

- Group and project listings are filtered; another group's members and another project's metadata, environments and members are not disclosed to ungranted users.
- Group management remains system-administrator-only. Viewers and developers cannot create environments or change project grants; a project administrator can do so only in the granted project. Removing a grant takes effect for the user's existing session.
- Retention and service-credential management follow the project boundary. Viewer and developer service tokens can read their own environment's retention but cannot manage credentials or policy, access a different environment, or enter project-management routes.
- Missing or guessed group, project and environment identifiers are rejected, and a token from one environment cannot be revoked through another environment's route.

The full `go test -count=1 ./...` suite and `go vet ./...` passed with the test included. This does not establish scoped capture, searches/attachments, live-connection revocation or full release acceptance; those remain M1.5–M1.9.
