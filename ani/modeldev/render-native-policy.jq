# Input and CEL match deploy/modeldev-tenant-policy/render.py at the pinned
# ModelDev 1.6.0 source revision. The template contains only the six native
# policy/binding objects; privileged bootstrap RBAC is installed separately.
def serviceaccount: type == "string" and test("^system:serviceaccount:[a-z0-9.-]+:[a-z0-9.-]+$");
# The emitted 1.6.0 policies use actor usernames, not ServiceAccount UIDs.
def actor($name): type == "object" and .username == $name;
def trusted: (.node_principals + [.network_metadata_writer, .network_status_writer, .gc_finalizer_writer.username, .scheduler_writer.username, .device_plugin_writer.username, .principals.trainer, .principals.jobset] | unique | sort);
def update_actors: (.principals as $p | ([$p[]] - [$p.persistence_agent, $p.trainer, $p.jobset, $p.dataset_control] + [$p.control]) | unique | sort);
def replace_literal($old; $new): split($old) | join($new);
def replace_inputs($p; $sentinel; $old_trust; $new_trust; $old_updates; $new_updates; $ca):
  replace_literal(($old_trust|tojson); ($new_trust|tojson)) |
  replace_literal(($old_updates|tojson); ($new_updates|tojson)) |
  replace_literal(("object.subjects[0].name == " + (($sentinel.kfp_api | split(":")[3])|tojson) + " && object.subjects[0].namespace == " + (($sentinel.kfp_api | split(":")[2])|tojson));
                  ("object.subjects[0].name == " + (($p.kfp_api | split(":")[3])|tojson) + " && object.subjects[0].namespace == " + (($p.kfp_api | split(":")[2])|tojson))) |
  reduce ($sentinel | keys[]) as $key (. ; replace_literal(($sentinel[$key]|tojson); ($p[$key]|tojson))) |
  replace_literal(("sentinel-ca"|tojson); ($ca|tojson));

if ($input|length) != 1 or ($sentinel|length) != 1 or ($template|length) != 1 then error("exactly one JSON document per input required") else . end |
$input[0] as $c | $sentinel[0] as $s |
if ($c | keys) != (["principals", "node_principals", "kfp_ca_key", "network_metadata_writer", "network_status_writer", "gc_finalizer_writer", "scheduler_writer", "device_plugin_writer"] | sort) then error("exact native policy inputs required")
elif ($c.principals | keys) != (["control", "webhook", "kfp_api", "argo", "trainer", "jobset", "job_controller", "persistence_agent", "maintenance", "dataset_control"] | sort) then error("exact platform principals required")
elif any($c.principals[]; type != "string" or length == 0 or contains("*")) then error("invalid platform principal")
elif $c.principals.control != "system:serviceaccount:ani-system:modeldev-control" or $c.principals.webhook != "system:serviceaccount:ani-system:ani-modeldev-webhook" then error("fixed ModelDev identities required")
elif any($c.principals | to_entries[] | select(.key != "maintenance"); .value | serviceaccount | not) then error("invalid controller ServiceAccount")
elif ($c.kfp_ca_key | type != "string" or (test("^[A-Za-z0-9._-]+$") | not)) then error("invalid KFP CA key")
elif ($c.network_metadata_writer | serviceaccount | not) or ($c.network_status_writer | serviceaccount | not) then error("invalid network identities")
elif ($c.gc_finalizer_writer | actor("system:serviceaccount:kube-system:generic-garbage-collector") | not) or ($c.scheduler_writer | actor("system:serviceaccount:volcano-system:ani-volcano-scheduler") | not) or ($c.device_plugin_writer | actor("system:serviceaccount:kube-system:volcano-device-plugin") | not) then error("ModelDev platform actor usernames required")
elif ([$c.network_metadata_writer, $c.network_status_writer, $c.gc_finalizer_writer.username, $c.scheduler_writer.username, $c.device_plugin_writer.username] as $writers | ($writers | unique | length) != 5 or any($writers[]; . as $v | any($c.principals[]; . == $v))) then error("platform actor identities must be separate")
elif ($c.node_principals | type != "array" or length == 0 or length > 64 or length != (unique|length) or any(.[]; type != "string" or (test("^system:node:[a-z0-9.-]+$") | not))) then error("exact node principals required")
else ($c|trusted) as $new_trust | ($s|trusted) as $old_trust | ($c|update_actors) as $new_updates | ($s|update_actors) as $old_updates |
  $template[0] | walk(if type == "string" then replace_inputs($c.principals; $s.principals; $old_trust; $new_trust; $old_updates; $new_updates; $c.kfp_ca_key) else . end)
end
