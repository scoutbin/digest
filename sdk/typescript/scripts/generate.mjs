import { compileFromFile } from "json-schema-to-typescript";
import { writeFile } from "node:fs/promises";

const schema = new URL("../../../schema/digest-1.schema.json", import.meta.url);
const out = new URL("../src/report.generated.ts", import.meta.url);

await writeFile(
  out,
  await compileFromFile(schema.pathname, { additionalProperties: false }),
);
