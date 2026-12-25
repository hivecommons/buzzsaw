package forgejo

// MergeRetries exposes the retry bound to the tests.
const MergeRetries = mergeRetries

// RefusedMergeableRounds exposes the bound on 405 refusals of a mergeable
// pull request to the tests.
const RefusedMergeableRounds = refusedMergeableRounds

// PageSize exposes the listing page size to the tests, so a host mock can
// serve a listing whose first page is full.
const PageSize = pageSize
