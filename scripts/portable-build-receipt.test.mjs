import assert from 'node:assert/strict';
import { generateKeyPairSync, verify } from 'node:crypto';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { canonicalJSON, produceBuildReceipts } from './portable-build-receipt.mjs';

const repository = 'javaDevJT/website';
const targets = [
  { imageRepository: 'javadevjt/website', publisherJobName: 'Build and Push Docker Image' },
  { imageRepository: 'javadevjt/website-ssh', publisherJobName: 'Build and Push SSH Portfolio Image' },
];
const digests = ['a', 'b'].map(letter => 'sha256:' + letter.repeat(64));
const source = 'c'.repeat(40);
const workflowPath = '.github/workflows/deploy.yml';
const repo = { id: 17, full_name: repository, default_branch: 'main' };
const api = 'https://api.github.com/repos/' + repository;
const passed = { status: 'completed', conclusion: 'success', head_sha: source };

// Exercise the production producer without looking up credentials or contacting a service.
function fixture() {
  const { privateKey, publicKey } = generateKeyPairSync('ed25519');
  const jobs = targets.map(({ publisherJobName }, i) => ({
    ...passed, id: 30 + i, name: publisherJobName, run_id: 11, run_attempt: 2,
    check_run_url: api + '/check-runs/' + (50 + i),
  }));
  const checks = jobs.map((job, i) => ({
    ...passed, id: 50 + i, name: job.name, app: { id: 1 }, check_suite: { id: 8 },
  }));
  const routes = new Map([
    [api, repo],
    [api + '/actions/runs/11/attempts/2', {
      ...passed, id: 11, run_attempt: 2, head_branch: 'main', repository: repo,
      head_repository: repo, event: 'workflow_run', workflow_id: 4, path: workflowPath, check_suite_id: 8,
    }],
    [api + '/actions/workflows/4', { id: 4, path: workflowPath, state: 'active' }],
    [api + '/check-suites/8', { id: 8, head_sha: source }],
    [api + '/actions/runs/11/attempts/2/jobs?per_page=100', { jobs, total_count: jobs.length }],
    [api + '/check-suites/8/check-runs?per_page=100', { check_runs: checks, total_count: checks.length }],
  ]);
  const submitted = [];
  const options = {
    repository, githubApiUrl: 'https://api.github.com/', githubRepositoryId: repo.id,
    githubToken: 'test-only', sourceRunId: 11,
    sourceRunAttempt: 2, trustedWorkflowId: 4, trustedWorkflowPath: workflowPath,
    repositoryId: '11111111-1111-4111-8111-111111111111', publisherIdentity: 'website-test',
    instanceUrl: 'https://quarterback.invalid', receiptToken: 'test-only', imageTargets: targets,
    signingKeyPem: privateKey.export({ type: 'pkcs8', format: 'pem' }),
    fetchImpl: async (url, init) => {
      const href = String(url);
      if (routes.has(href)) return Response.json(routes.get(href));
      if (href === 'https://quarterback.invalid/api/v1/build-receipts') {
        assert.equal(init.method, 'POST');
        submitted.push(JSON.parse(init.body));
        return Response.json({}, { status: 201 });
      }
      const i = jobs.findIndex(job => href === api + '/actions/jobs/' + job.id + '/logs');
      assert.notEqual(i, -1, href);
      return new Response(`2026-12-29T10:00:00Z QB_BUILD_RECEIPT_V1 source_sha=${source} run_id=11 run_attempt=2 digest=${digests[i]}\n`);
    },
  };
  return { publicKey, options, jobs, submitted };
}

test('the website and SSH publisher names match their distinct receipt and image targets', async () => {
  const workflow = readFileSync(new URL('../' + workflowPath, import.meta.url), 'utf8').replace(/\s+/g, ' ');
  assert.ok(workflow.includes('name: ${{ matrix.publisher }}'));
  assert.ok(workflow.includes('images: ${{ env.REGISTRY }}/${{ github.repository }}${{ matrix.suffix }}'));
  const { publicKey, options, submitted } = fixture();
  await produceBuildReceipts(options);
  assert.equal(submitted.length, 2);
  for (const [i, target] of targets.entries()) {
    const suffix = target.imageRepository.slice('javadevjt/website'.length);
    const expectedRow = `- publisher: ${target.publisherJobName} suffix: ${suffix || "''"} context: ${i ? './ssh' : '.'} `;
    assert.ok(workflow.includes(expectedRow), expectedRow);
    const { attestation, ...receipt } = submitted[i];
    assert.equal(receipt.imageRepository, 'ghcr.io/' + target.imageRepository);
    assert.equal(receipt.imageDigest, digests[i]);
    assert.equal(receipt.sourceCommit, source);
    assert.equal(attestation.digest, digests[i]);
    assert.ok(verify(null, Buffer.from(canonicalJSON(receipt)), publicKey, Buffer.from(attestation.signature, 'base64')));
  }
});

test('a failed SSH publisher prevents signing the run', async () => {
  const { jobs, options, submitted } = fixture();
  jobs[1].conclusion = 'failure';
  await assert.rejects(produceBuildReceipts(options), /job check that did not pass/);
  assert.equal(submitted.length, 0);
});
