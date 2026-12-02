#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 2 ]]; then
    printf 'usage: %s <artifact-root> <repository-manifest>\n' "$0" >&2
    exit 2
fi

artifacts="$1"
manifest="$2"
while IFS= read -r repository; do
    legacy="${artifacts}/parity-legacy-${repository}/legacy-summary"
    shared="${artifacts}/parity-shared-${repository}/shared-summary"
    [[ -s "${legacy}" && -s "${shared}" ]]
    jq -e --slurp '
      def mutation_map:
        reduce .[] as $record ({};
          ($record | split("\t")) as $fields |
          if ($fields | length) == 3 and ($fields[2] | test("^[0-9]+$")) then
            .[($fields[0] + "\u0000" + $fields[1])] = ($fields[2] | tonumber)
          else
            error("invalid mutation summary record")
          end
        );
      length == 2 and
      .[0].schema_version == 2 and
      .[1].schema_version == 2 and
      .[0].mode == "legacy" and
      .[1].mode == "shared" and
      .[0].content_digest == .[1].content_digest and
      .[0].check_status == 0 and
      .[0].repository_check_status == null and
      .[1].repository_check_status == 0 and
      .[1].gates_status == 0 and
      .[0].lint_floor == [] and
      ([.[1].lint_floor[] | split("\t") | select(length == 2 and (.[1] == "passed" or .[1] == "findings")) | .[0]]) ==
        ([.[1].effective_gates[] | split("\t") | select(.[1] == "lint") | .[0]]) and
      .[0].service_cleanup_status == 0 and
      .[1].service_cleanup_status == 0 and
      .[0].selected_modules == .[1].selected_modules and
      .[0].effective_gates == .[1].effective_gates and
      .[0].required_services == .[1].required_services and
      .[0].release_units == .[1].release_units and
      .[0].coverage == .[1].coverage and
      .[0].mutation as $legacy_records |
      .[1].mutation as $shared_records |
      ($legacy_records | mutation_map) as $legacy_mutation |
      ($shared_records | mutation_map) as $shared_mutation |
      ($legacy_records | length) == ($legacy_mutation | length) and
      ($shared_records | length) == ($shared_mutation | length) and
      ($legacy_mutation | keys) == ($shared_mutation | keys) and
      all($legacy_mutation | to_entries[];
        $shared_mutation[.key] >= .value) and
      .[0].release_decision == .[1].release_decision
    ' "${legacy}" "${shared}" >/dev/null
    printf '%s: compatible\n' "${repository}"
done < <(jq -r '.repositories[].name' "${manifest}")
