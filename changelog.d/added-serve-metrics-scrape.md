`serve`: ship a scrape path for the deployed `/metrics` exposition. The
serve manifest deployed a pod with a rich metrics endpoint and no way for a
collector to find it: no `prometheus.io` annotations, no ServiceMonitor and
no documented collection path, so every failure-signal series the README
documents was emitted into the void unless the target cluster happened to
discover the pod by some other convention, and the shipped alert rules had
nothing evaluating them. The pod template in `deploy/buzzsaw-serve.yaml`
now carries the standard `prometheus.io/scrape`, `prometheus.io/port` and
`prometheus.io/path: /metrics` annotations, so annotation-based Prometheus
discovery and most cluster collectors scrape the endpoint with no extra
setup, hitting the pod directly (what `BuzzsawReadyzFailing` needs to hold
through an outage). A test in `internal/server` pins the annotation port to
the manifest's own `http` container port so the two cannot drift, and the
README Deploy section names the mechanism and the ServiceMonitor
alternative for Prometheus Operator clusters.
