package schema

// Schema is the predefined SpiceDB schema for SpiceBox.
// Everything is scoped to a session. Default deny — only explicitly allowed things pass.
//
// Intermediate "rule" resources hold individual caveat-guarded permissions.
// The main resources collect rules via arrows, so SpiceDB evaluates the union
// of all matching rules when checking a permission — supporting multiple
// allowed paths/prefixes/domains per category.
//
// Each rule and resource also has approval_required/needs_approval counterparts
// to track which permissions require user confirmation vs auto-approval.
const Schema = `
definition session {}

caveat file_path_match(requested_path string, allowed_path string) {
    requested_path.startsWith(allowed_path)
}

caveat file_path_and_suffix_match(requested_path string, allowed_path string, allowed_suffix string) {
    requested_path.startsWith(allowed_path) && requested_path.endsWith(allowed_suffix)
}

caveat file_path_and_basename_prefix_match(requested_path string, allowed_path string, allowed_basename_prefix string) {
    requested_path.startsWith(allowed_path) && requested_path.matches("(^|/)" + allowed_basename_prefix + "[^/]*$")
}

caveat file_path_equals(requested_path string, allowed_path string) {
    requested_path == allowed_path
}

caveat bash_command_match(requested_command string, allowed_prefix string) {
    requested_command.startsWith(allowed_prefix)
}

caveat url_domain_match(requested_url string, allowed_domain string) {
    requested_url.contains(allowed_domain)
}

caveat mcp_param_prefix_match(requested_value string, allowed_prefix string) {
    requested_value.startsWith(allowed_prefix)
}

caveat mcp_tool_name_match(requested_tool string, allowed_prefix string) {
    requested_tool.startsWith(allowed_prefix)
}

// --- Rule definitions (one instance per permission rule) ---

definition file_rule {
    relation granted: session with file_path_match | session with file_path_and_suffix_match | session with file_path_and_basename_prefix_match | session with file_path_equals | session
    relation approval_required: session with file_path_match | session with file_path_and_suffix_match | session with file_path_and_basename_prefix_match | session with file_path_equals | session
    relation approval_exempt: session with file_path_match | session with file_path_and_suffix_match | session with file_path_and_basename_prefix_match | session with file_path_equals | session
    permission check = granted
    permission needs_approval = approval_required
    permission is_exempt = approval_exempt
}

definition bash_rule {
    relation granted: session with bash_command_match | session
    relation approval_required: session with bash_command_match | session
    relation approval_exempt: session with bash_command_match | session
    permission check = granted
    permission needs_approval = approval_required
    permission is_exempt = approval_exempt
}

definition url_rule {
    relation granted: session with url_domain_match | session
    relation approval_required: session with url_domain_match | session
    relation approval_exempt: session with url_domain_match | session
    permission check = granted
    permission needs_approval = approval_required
    permission is_exempt = approval_exempt
}

definition mcp_rule {
    relation granted: session with mcp_param_prefix_match | session with mcp_tool_name_match | session
    relation approval_required: session with mcp_param_prefix_match | session with mcp_tool_name_match | session
    relation approval_exempt: session with mcp_param_prefix_match | session with mcp_tool_name_match | session
    permission check = granted
    permission needs_approval = approval_required
    permission is_exempt = approval_exempt
}

// --- Resource definitions (collect rules via arrows) ---

definition file_resource {
    relation reader: file_rule
    relation writer: file_rule
    relation read_excluded: file_rule
    relation write_excluded: file_rule
    permission read = reader->check - read_excluded->check
    permission write = writer->check - write_excluded->check
    permission read_needs_approval = (reader->needs_approval - reader->is_exempt) - read_excluded->check
    permission write_needs_approval = (writer->needs_approval - writer->is_exempt) - write_excluded->check
}

definition bash_resource {
    relation executor: bash_rule
    relation execute_excluded: bash_rule
    permission execute = executor->check - execute_excluded->check
    permission execute_needs_approval = (executor->needs_approval - executor->is_exempt) - execute_excluded->check
}

definition web_resource {
    relation fetcher: url_rule
    relation fetch_excluded: url_rule
    relation searcher: session
    relation search_approval_required: session
    permission fetch = fetcher->check - fetch_excluded->check
    permission search = searcher
    permission fetch_needs_approval = (fetcher->needs_approval - fetcher->is_exempt) - fetch_excluded->check
    permission search_needs_approval = search_approval_required
}

definition mcp_tool {
    relation invoker: mcp_rule
    relation invoke_excluded: mcp_rule
    permission invoke = invoker->check - invoke_excluded->check
    permission invoke_needs_approval = (invoker->needs_approval - invoker->is_exempt) - invoke_excluded->check
}

definition agent_resource {
    relation spawner: session
    relation spawn_approval_required: session
    permission spawn = spawner
    permission spawn_needs_approval = spawn_approval_required
}

definition tool_category {
    relation allowed: session
    relation approval_required: session
    permission use = allowed
    permission needs_approval = approval_required
}
`
