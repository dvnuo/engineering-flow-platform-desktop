// The stand-in's diagnostics (internal/desktop/diagnostics.go): the log Go
// keeps of a card's Test that failed, which Copy details copies, and Export
// diagnostics in Settings → Help.

import type { Api, CardTest } from '../api';
import { sleep } from './core';

const kept = new Map<string, string>();

/** Today in Hong Kong, as the zip's name has it. */
const hongKongDay = () => new Date(Date.now() + 8 * 3600_000).toISOString().slice(0, 10);

/**
 * A test that failed gets a log, the way Go keeps one (runlog.go): what ran, the facts of this computer and the
 * tool's whole output, with made-up values.
 */
export function withLog(connector: string, title: string, tool: string, args: string[], test: CardTest): CardTest {
  if (test.ok) return test;
  const now = new Date();
  const stamp = now.toISOString().replace(/[-:]/g, '');
  const logId = `${stamp}-${tool}-${Math.floor(Math.random() * 0xffffff).toString(16).padStart(6, '0')}.log`;
  const hk = new Date(now.getTime() + 8 * 3600_000).toISOString().replace('T', ' ').slice(0, 23);
  const envelope = JSON.stringify({ ok: false, error: { code: 'auth_failed', message: test.message, hint: test.hint } }, null, 2);
  kept.set(logId, [
    "Spark: a connector's tool that failed",
    '',
    `Time:        ${hk} Hong Kong (UTC+8)`,
    'Spark:       0.0.0-demo',
    `Tool build:  ${tool} 0123456789abcdef, the build the EFP Portal offers`,
    'OS:          windows/amd64',
    'Assistant:   spark:test',
    `Connector:   ${connector} (${title})`,
    `Tool:        C:\\Users\\demo\\AppData\\Local\\Spark\\tools\\${tool}\\0123456789abcdef\\${tool}.exe`,
    `Args:        ${args.map((a) => JSON.stringify(a)).join(' ')}`,
    'Folder:      C:\\Users\\demo\\AppData\\Roaming\\Spark\\tools\\test',
    'Exit code:   1',
    'Duration:    2.418 s',
    '',
    'Environment (values of these only):',
    '  AWS_DEFAULT_REGION=ap-east-1',
    '  AWS_REGION is not set',
    '  AWS_CA_BUNDLE=C:\\Users\\demo\\AppData\\Roaming\\Spark\\tools\\certs\\ca-bundle-5f1c.pem (46089 bytes, sha256 5f1c…)',
    '  HTTPS_PROXY=http://proxy.demo.example:8080',
    '  HTTP_PROXY=http://proxy.demo.example:8080',
    '  NO_PROXY=localhost,.demo.example',
    "  adfs-assume on the tool's PATH: C:\\Python312\\Scripts\\adfs-assume.exe",
    "  saml2aws on the tool's PATH: not found",
    'Other variables (names only):',
    '  APPDATA, AWS_CONFIG_FILE, AWS_SHARED_CREDENTIALS_FILE, EFPD_S1, EFP_CONFIG, PATH, PATHEXT, TEMP, USERPROFILE',
    '',
    `--- Standard output (${envelope.length + 1} bytes) ---`,
    envelope,
    '--- end of standard output ---',
    '',
    '--- Standard error: nothing ---',
    '',
  ].join('\n'));
  return { ...test, logId };
}

export function demoDiagnostics(): Pick<Api, 'RunLog' | 'ExportDiagnostics'> {
  return {
    async RunLog(id) {
      await sleep(120);
      const text = kept.get(id);
      if (!text) throw 'the log of that run is no longer on this computer: Spark keeps the newest 50';
      return text;
    },
    async ExportDiagnostics() {
      await sleep(700);
      return `C:\\Users\\demo\\Downloads\\Spark-diagnostics-${hongKongDay()}.zip`;
    },
  };
}
