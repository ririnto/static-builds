function(release_tag='', previous_manifest=null, changed_paths='', runner_tag='')
  local metadata = import '../../metadata.json';
  local branch = std.extVar('BRANCH');
  local targetFilter = std.extVar('TARGET');

  local versionSuffix =
    if branch != '' && branch != 'main'
    then '-beta'
    else '';

  local changed = [path for path in std.split(changed_paths, '\u0000') if path != '' && !std.endsWith(path, '.md')];
  local sharedFiles = ['.dockerignore', '.goreleaser.yaml', 'Taskfile.yaml', 'compose.yaml', 'go.mod', 'go.sum', 'templates/static-release.yml'];
  local sharedDirectories = ['cmd/', 'internal/', '.github/actions/download-sources/', '.github/actions/setup-buildkit/'];
  local shared = std.any([
    std.member(sharedFiles, path) || std.any([std.startsWith(path, dir) for dir in sharedDirectories])
    for path in changed
  ]);
  local targets =
    if targetFilter != '' then [targetFilter]
    else if release_tag != '' then error 'release tags require one target'
    else [
      t
      for t in std.objectFields(metadata)
      if previous_manifest == null || shared || std.get(previous_manifest, t) != metadata[t] ||
         std.any([std.startsWith(path, t + '/') for path in changed])
    ];

  std.manifestYamlDoc(
    if std.length(targets) == 0 then {
      'no-affected-packages': {
        image: 'alpine',
        rules: [{ 'if': '$CI_PIPELINE_SOURCE == "parent_pipeline"' }],
        script: ['echo "No affected packages."'],
      },
    } else { stages: ['build'], include: [
      {
        component: std.extVar('COMPONENT_REF'),
        inputs:
          { stage: 'build', target: t, package_name: if release_tag != '' then release_tag else '%s-%s%s' % [t, metadata[t].env[metadata[t].version_env_var], versionSuffix], release_tag: release_tag, run_policy: if release_tag != '' then 'on_success' else 'manual', runner_tags: if runner_tag == '' then [] else [runner_tag] },
      }
      for t in targets
    ] },
    indent_array_in_object=true,
    quote_keys=false,
  )
