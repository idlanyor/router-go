// Regenerates prompts.json and rtk_golden.json from the JavaScript implementation. From gateway/:
//   bun tokensaver/testdata/golden.mjs "$PWD/../api/src/open-sse" "$PWD/tokensaver"
const root = process.argv[2], out = process.argv[3];
const { compressMessages } = await import(`${root}/rtk/index.js`);
const { CAVEMAN_PROMPTS } = await import(`${root}/rtk/cavemanPrompts.js`);
const { PONYTAIL_PROMPTS } = await import(`${root}/rtk/ponytailPrompt.js`);
await Bun.write(`${out}/prompts.json`, JSON.stringify({ caveman: CAVEMAN_PROMPTS, ponytail: PONYTAIL_PROMPTS }, null, 1) + "\n");
const n = (count, fn) => Array.from({ length: count }, (_, i) => fn(i));
const inputs = {
  diff: n(7, f => `diff --git a/src/f${f}.go b/src/f${f}.go\nindex 1..2 100644\n--- a/src/f${f}.go\n+++ b/src/f${f}.go\n@@ -1,200 +1,200 @@ func x()\n context\n${n(130, i => `+added ${i}\n-removed ${i}`).join("\n")}\n\\ No newline`).join("\n"),
  diffSmall: `diff --git a/a b/a\n@@ -1 +1 @@\n${n(20, () => " leading context").join("\n")}\n-old\n+new\n` + n(20, () => " trailing context").join("\n"),
  statusLong: `On branch main\nChanges to be committed:\n${n(14, i => `\tnew file:   s${i}.go`).join("\n")}\nChanges not staged for commit:\n${n(12, i => `\tmodified:   m${i}.go`).join("\n")}\n\tboth modified:   c.go\n`,
  porcelain: "## main...origin/main\n" + n(30, i => `M  staged/file${i}.go`).join("\n") + "\n" + n(15, i => ` M changed${i}.go`).join("\n") + "\n" + n(15, i => `?? new${i}.go`).join("\n") + "\nUU clash.go\n",
  log: n(80, i => `commit ${String(i).padStart(7, "a")}bcdef\nAuthor: Dev <d@x>\nDate:   Mon Jan 1\n\n    subject ${i}\n\n    body line\n    more body\n\n 3 files changed, 2 insertions(+)\ndiff --git a/x b/x\n`).join("\n"),
  graph: n(30, i => `* commit ${"abcdef0123".slice(0, 8)}${i % 10}\n| Author: A\n| \n|     fix thing ${i}\n| \n|     long explanation of the change that goes on`).join("\n"),
  build: n(40, i => `npm warn deprecated pkg${i}@1.0.0: old`).join("\n") + "\n" + n(8, i => `npm warn something ${i}`).join("\n") + "\nnpm error code E1\nadded 500 packages in 3s\n12 packages are looking for funding\n",
  cargo: n(50, i => `   Compiling crate${i} v1.0`).join("\n") + "\nerror[E0308]: mismatched types\n --> src/main.rs:2:5\n  |\n2 |     x\n  = note: n\n\nwarning: unused\n    Finished dev in 2s\n",
  grep: n(90, i => `src/dir/file${i % 4}.go:${i + 1}:    return value(${i})  `).join("\n"),
  find: n(300, i => `./pkg/d${i % 25}/file_${i}.go`).join("\n"),
  tree: "\n.\n" + n(250, i => `│   ├── file${i}.go`).join("\n") + "\n\n3 directories, 250 files\n\n",
  ls: "total 96\ndrwxr-xr-x 2 u g 4096 Jan  5 10:00 .\ndrwxr-xr-x 2 u g 4096 Jan  5 10:00 node_modules\ndrwxr-xr-x 2 u g 4096 Jan  5 10:00 src\n" + ["a.go", "b.go", "c.js", "d.md", "e.ts", "f.py", "g.rs", "Makefile", ".env"].map((name, i) => `-rw-r--r-- 1 u g ${[1280, 12, 1048576, 1310720, 1023, 2560, 0, 99999, 7][i]} Feb 11  2025 ${name}`).join("\n") + "\nlrwxrwxrwx 1 u g 3 Mar  1 09:30 link -> a.go\n",
  search: "Result of search in '/repo' (total 260 files):\n" + n(260, i => `- /repo/p${i % 23}/f${i}.ts`).join("\n"),
  numbered: n(400, i => `  ${i + 1}|const value${i} = ${i};`).join("\n"),
  dedup: n(40, () => "retrying connection to server").join("\n") + "\n\n\n\n" + n(10, i => `step ${i}\nstep ${i}\nstep ${i}`).join("\n") + "\n",
  truncate: "x\n" + "\n".repeat(300) + "y".repeat(600),
  unicode: n(30, () => "héllo wörld 😀 same line").join("\n"),
  small: "tiny output",
  unstructured: "z".repeat(900),
};
const golden = Object.entries(inputs).map(([name, input]) => {
  const body = { messages: [{ role: "tool", content: input }] };
  compressMessages(body, true);
  return { name, input, output: body.messages[0].content };
});
await Bun.write(`${out}/testdata/rtk_golden.json`, JSON.stringify(golden) + "\n");
for (const { name, input, output } of golden) console.log(name, input.length, "->", output.length);
