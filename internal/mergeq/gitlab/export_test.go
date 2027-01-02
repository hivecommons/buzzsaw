package gitlab

// PageSize exposes the listing page size to the tests, so a host mock can
// serve a listing whose first page is full.
const PageSize = pageSize

// WaitForBranch exposes the production visibility wait to the live harness.
var WaitForBranch = waitForBranch
