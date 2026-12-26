local metadata = import '../../metadata.json';
local publish = std.extVar('PUBLISH');
local versionSuffix = if std.extVar('BRANCH') == std.extVar('DEFAULT_BRANCH') then '' else '-beta';
local runnerTag = std.extVar('RUNNER_TAG');

local previousManifest = std.extVar('PREVIOUS_MANIFEST');
local changed = [
  path
  for path in std.split(std.extVar('CHANGED_PATHS'), '\u0000')
  if path != '' && !std.endsWith(path, '.md')
];
local sharedFiles = ['.dockerignore', '.goreleaser.yaml', 'Taskfile.yaml', 'compose.yaml', 'go.mod', 'go.sum', 'templates/static-release.yml'];
local sharedDirectories = ['cmd/', 'internal/', '.github/actions/download-sources/', '.github/actions/setup-buildkit/'];
local shared = std.any([
  std.member(sharedFiles, path) || std.any([std.startsWith(path, dir) for dir in sharedDirectories])
  for path in changed
]);
local targets =
  if publish then std.parseJson(std.extVar('SELECTED_TARGETS'))
  else [
    target
    for target in std.objectFields(metadata)
    if previousManifest == null || shared || std.get(previousManifest, target) != metadata[target] ||
       std.any([std.startsWith(path, target + '/') for path in changed])
  ];

assert std.isArray(targets) : 'Package selection must be an array of target names';
std.manifestYamlDoc(
  if std.length(targets) == 0 then {
    'no-affected-packages': {
      image: 'alpine',
      rules: [{ 'if': '$CI_PIPELINE_SOURCE == "parent_pipeline"' }],
      script: ['echo "No affected packages."'],
    },
  } else {
    stages: ['build'],
    include: [
      local version = metadata[target].env[metadata[target].version_env_var];
      {
        component: std.extVar('COMPONENT_REF'),
        inputs: {
          stage: 'build',
          target: target,
          version: version,
          package_name: '%s-%s%s' % [target, version, versionSuffix],
          run_policy: if publish then 'on_success' else 'manual',
          publish: publish,
          runner_tags: if runnerTag == '' then [] else [runnerTag],
        },
      }
      for target in targets
    ],
  },
  indent_array_in_object=true,
  quote_keys=false,
)
