import { copyFileSync, mkdtempDisposableSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { pathToFileURL } from "node:url";

import {
  evidence,
  fixture,
  manifest,
  plan
} from "../../../update-metadata-dependencies/scripts/fixture.ts";
import { runTlc } from "../tlc.ts";

const versions = [plan.old, plan.next];
const snapshots = versions.flatMap((first) =>
  versions.map((second) => ({
    pins: [first, second],
    source: manifest(first, second)
  }))
);
const evidenceCases = {
  matched: evidence,
  wrongArchive: {
    ...evidence,
    artifacts: ["https://project.example/source-3.4.8.tgz"]
  },
  malformed: { ...evidence, support: "https:project.example" }
};
const selections = [[], ["first"], ["second"], plan.targets];

using directory = mkdtempDisposableSync(
  path.join(tmpdir(), "metadata-update-")
);
const observations = [];
for (const { pins: before, source } of snapshots) {
  for (const targets of selections) {
    for (const [kind, links] of Object.entries(evidenceCases)) {
      for (const write of [false, true]) {
        const { contents, run } = fixture(directory.path, source);
        const { status } = run({ ...plan, targets, evidence: links }, write);
        const result = contents();
        // An unknown snapshot includes any change outside the two version strings.
        const after =
          snapshots.find((item) => item.source === result)?.pins ?? [];
        observations.push({
          input: { before, targets, evidence: kind, write },
          status,
          after
        });
      }
    }
  }
}
writeFileSync(
  path.join(directory.path, "observations.json"),
  JSON.stringify(observations)
);
console.log("Observed metadata updates:", observations.length);
// The native CLI resolves JsonDeserialize paths relative to the model.
const model = pathToFileURL(path.join(directory.path, "MetadataUpdate.tla"));
copyFileSync(
  new URL("../../assets/metadata-update/MetadataUpdate.tla", import.meta.url),
  model
);
runTlc(
  model,
  new URL("../../assets/metadata-update/MetadataUpdate.cfg", import.meta.url),
  directory.path
);
