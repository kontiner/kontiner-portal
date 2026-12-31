import { parseAllDocuments } from 'yaml';
import { expect, it } from 'vitest';
import { addEnv, addWorkload, nameProblem, parse, removeEnv, removeWorkload, renameBox, renameWorkload, setEnv, setField, type Model } from './builder.ts';

const shop = `# The shop. Ask ops before a change.
apiVersion: kontiner.io/v1alpha1
kind: Box
metadata: {name: shop}
spec:
  members: # in order
    - {kind: Workload, name: web} # the site
    - {kind: Volume, name: data}
    - {kind: Service, name: web}
---
# The site itself
apiVersion: kontiner.io/v1alpha1
kind: Workload
metadata: {name: web}
spec:
  image: "registry.example/web:1"   # pinned
  replicas: 2
  env:
    - {name: MODE, value: 'a, b'}   # why
    - name: EMPTY
      value: ""
  resources: {requests: {cpu: 500m, memory: 64Mi}}
  volumes:
    - {name: data, mountPath: /data}
  scaling:
    mode: manual   # no autoscaler
  futureField: {keep: [1, 2]}
---
apiVersion: kontiner.io/v1alpha1
kind: Service
metadata: {name: web}
spec: {workload: web, protocol: http, port: 80, targetPort: 8080}
`;

const model = (text: string): Model => {
	const p = parse(text);
	if (!p.model) throw new Error(p.error);
	return p.model;
};
const json = (text: string) => parseAllDocuments(text).map((d) => (d as { toJSON(): unknown }).toJSON());
/** The lines that differ. */
const diff = (a: string, b: string) => {
	const [x, y] = [a.split('\n'), b.split('\n')];
	return [...x.filter((l) => !y.includes(l)).map((l) => '-' + l), ...y.filter((l) => !x.includes(l)).map((l) => '+' + l)];
};

it('reads what the forms show, and names the rest', () => {
	const m = model(shop);
	expect(m.box?.name).toBe('shop');
	expect(m.others).toEqual(['Service web']);
	expect(m.warnings).toEqual([]);
	const w = m.workloads[0];
	expect(w.fields.image.text).toBe('registry.example/web:1');
	expect([w.fields.replicas.text, w.fields.cpuRequest.text, w.fields.memoryLimit.text]).toEqual(['2', '500m', '']);
	expect(w.env.map((e) => [e.name.text, e.value.text])).toEqual([['MODE', 'a, b'], ['EMPTY', '']]);
	expect(w.others).toEqual(['volumes', 'scaling', 'futureField']);
});

it('changes a value and no other character', () => {
	expect(diff(shop, setField(shop, 1, 'image', 'registry.example/web:2'))).toEqual(['-  image: "registry.example/web:1"   # pinned', '+  image: "registry.example/web:2"   # pinned']);
	expect(diff(shop, setField(shop, 1, 'replicas', '3'))).toEqual(['-  replicas: 2', '+  replicas: 3']);
	expect(diff(shop, setField(shop, 1, 'memoryRequest', '1Gi'))).toEqual(['-  resources: {requests: {cpu: 500m, memory: 64Mi}}', '+  resources: {requests: {cpu: 500m, memory: 1Gi}}']);
	expect(diff(shop, setEnv(shop, 1, 0, 'value', "it's, {x}: #1"))).toHaveLength(2);
	expect(model(setEnv(shop, 1, 0, 'value', "it's, {x}: #1")).workloads[0].env[0].value.text).toBe("it's, {x}: #1");
});

it.each(['a}, b: {c', 'true', '007', 'null', '~', ' lead', '- x', '# no', 'a: b', '"', "'", '\\n', '*a', '&a', 'é→', '---', ''])('keeps the text %j as it is', (v) => {
	for (const i of [0, 1]) {
		const next = setEnv(shop, 1, i, 'value', v);
		const want = json(shop) as { spec: { env: { value: string }[] } }[];
		want[1].spec.env[i].value = v;
		expect(json(next)).toEqual(want);
	}
});

it('adds and takes out what is optional, and keeps comments and unknown fields', () => {
	let text = setField(shop, 1, 'memoryLimit', '128Mi');
	text = setField(text, 1, 'probePath', '/healthz');
	text = setField(text, 1, 'probePort', '8080');
	const want = json(shop) as { spec: Record<string, unknown> }[];
	want[1].spec.resources = { requests: { cpu: '500m', memory: '64Mi' }, limits: { memory: '128Mi' } };
	want[1].spec.readiness = { path: '/healthz', port: 8080 };
	expect(json(text)).toEqual(want);
	for (const c of ['# The shop. Ask ops before a change.', '# in order', '# the site', '# The site itself', '# pinned', '# why', '# no autoscaler']) expect(text).toContain(c);
	expect(text.split('---')[2]).toBe(shop.split('---')[2]);
	expect(text.split('---')[0]).toBe(shop.split('---')[0]);
	for (const f of ['memoryLimit', 'probePath', 'probePort'] as const) text = setField(text, 1, f, '');
	expect(json(text)).toEqual(json(shop));
	expect(setField(text, 1, 'pids', '')).toBe(text);
});

it('adds and removes environment variables', () => {
	let text = addEnv(addEnv(shop, 1), 1);
	expect(model(text).workloads[0].env.map((e) => e.name.text)).toEqual(['MODE', 'EMPTY', 'NAME', 'NAME_2']);
	for (let i = 0; i < 4; i++) text = removeEnv(text, 1, 0);
	expect((json(text)[1] as { spec: object }).spec).not.toHaveProperty('env');
	expect(model(addEnv(text, 1)).workloads[0].env).toHaveLength(1);
});

it('adds a workload, renames it everywhere, and removes it', () => {
	let text = addWorkload(shop, model(shop));
	let m = model(text);
	expect(m.workloads.map((w) => w.name)).toEqual(['web', 'web-2']);
	expect(text).toContain('- {kind: Workload, name: web-2}');
	text = renameWorkload(text, m, m.workloads[0], 'site');
	m = model(text);
	expect(m.warnings).toEqual([]);
	expect(json(text)[0]).toMatchObject({ spec: { members: [{ kind: 'Workload', name: 'site' }, { kind: 'Volume' }, { kind: 'Service', name: 'web' }, { kind: 'Workload', name: 'web-2' }] } });
	expect(json(text)[2]).toMatchObject({ metadata: { name: 'web' }, spec: { workload: 'site' } });
	text = removeWorkload(text, m, m.workloads[0]);
	m = model(text);
	expect(m.workloads.map((w) => w.name)).toEqual(['web-2']);
	expect(m.warnings).toEqual(['Service web is for workload site, which is not here.']);
	expect(text).toContain('# Ask'.slice(2));
	expect(model(renameBox(text, m, 'store')).box?.name).toBe('store');
});

it('follows a renamed workload in its Autoscaler, and writes no scaling key', () => {
	const scaled = shop + '---\napiVersion: kontiner.io/v1alpha1\nkind: Autoscaler\nmetadata: {name: web}\nspec: {workload: web, minReplicas: 2, maxReplicas: 6}\n';
	let text = renameWorkload(scaled, model(scaled), model(scaled).workloads[0], 'site');
	expect(json(text)[3]).toMatchObject({ metadata: { name: 'web' }, spec: { workload: 'site', maxReplicas: 6 } });
	text = removeWorkload(text, model(text), model(text).workloads[0]);
	expect(model(text).warnings).toEqual(['Service web is for workload site, which is not here.', 'Autoscaler web is for workload site, which is not here.']);
	expect(addWorkload('', model(''))).not.toContain('scaling');
});

it('starts a manifest from nothing', () => {
	for (const empty of ['', '\n', '# notes\n']) {
		const text = addWorkload(empty, model(empty));
		expect(model(text)).toMatchObject({ box: { name: 'my-box' }, workloads: [{ name: 'web' }], warnings: [] });
		expect(text.startsWith(empty.trim())).toBe(true);
		expect(json(removeWorkload(text, model(text), model(text).workloads[0])).filter(Boolean)).toHaveLength(1);
	}
});

it('says what is wrong, with the line, and shows no forms', () => {
	expect(parse(shop.replace('replicas: 2', 'replicas: [2')).error).toMatch(/^Line (1[7-9]|2\d): /);
	expect(parse(shop.replace('  replicas: 2', '  image: x')).error).toMatch(/^Line 17: /);
	expect(parse('just a text').error).toMatch(/line 1 needs a kind/);
	expect(parse(shop.slice(shop.indexOf('---') + 4)).error).toBe('This manifest has no Box.');
	expect(parse(shop + '---\n' + shop.split('---\n')[1]).error).toBe('Workload web is there twice.');
	expect(parse('%YAML 1.2\n---\n' + shop).error).toMatch(/directives/);
});

it('leaves to the text what a form cannot show', () => {
	const w = (yaml: string) => model(`apiVersion: v\nkind: Box\nmetadata: {name: a}\n---\nkind: Workload\nmetadata: {name: web}\nspec:\n${yaml}`).workloads[0];
	expect(w('  image: &i x\n  user: *i\n').locked).toMatch(/anchors/);
	expect(w('  image: [x]\n').fields.image.locked).toBe(true);
	expect(w('  resources: none\n').fields.cpuRequest.locked).toBe(true);
	expect(w('  env: {A: b}\n').envLocked).toBe(true);
	expect(w('  resources:\n').fields.cpuRequest).toEqual({ text: '', locked: false });
	expect(setField('kind: Workload\nspec:\n  resources:\n', 0, 'cpuRequest', '1')).toContain('requests:');
});

it('keeps the way a file is written', () => {
	const flat = 'kind: Workload\nmetadata:\n  name: web\nspec:\n  image: x\n  env:\n  - name: A\n    value: b\n';
	expect(setField(flat, 0, 'pids', '10')).toBe(flat + '  resources:\n    limits:\n      pids: 10\n');
	const wide = 'kind: Workload\nmetadata:\n    name: web\nspec:\n    image: x\n';
	expect(setField(wide, 0, 'pids', '10')).toBe(wide + '    resources:\n        limits:\n            pids: 10\n');
	const literal = 'kind: Workload\nspec:\n  image: x\n  files:\n    - path: /a\n      content: |\n        # not a comment\n\n        a: 1\n';
	expect(setField(literal, 0, 'replicas', '1')).toBe(literal + '  replicas: 1\n');
});

it('checks names', () => {
	expect(nameProblem('web-1', ['web'])).toBe('');
	expect(nameProblem('web', ['web'])).toMatch(/already/);
	for (const bad of ['', 'Web', '-a', 'a-', 'a.b', 'a'.repeat(64)]) expect(nameProblem(bad, [])).not.toBe('');
});
