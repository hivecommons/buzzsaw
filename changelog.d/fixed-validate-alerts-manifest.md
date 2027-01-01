CI now validates `deploy/buzzsaw-alerts.yaml` in the `deploy-manifest`
job. kubeconform checks the PrometheusRule against its CRD schema, read
from the datreeio CRDs catalog pinned to a commit. Before this change no
gate checked the file, so a misspelled field or an invalid `for:` duration
passed CI and surfaced only when an operator applied the manifest.
