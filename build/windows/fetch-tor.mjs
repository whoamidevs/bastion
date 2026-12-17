// Downloads the Tor Project's Expert Bundle for Windows, checks it against the
// checksum below and lays out the files Bastion needs in installer/tor.
// Run before building the installer: node build/windows/fetch-tor.mjs
//
// To update: take the version and its line from sha256sums-signed-build.txt at
// https://dist.torproject.org/torbrowser/<version>/
import { createHash } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { copyFileSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const version = '16.0.4';
const sha256 = 'a604c095282582fb7a466a47c945715f0ea148cbe8bbfe71a070970c702dbbd9';
const name = `tor-expert-bundle-windows-x86_64-${version}.tar.gz`;
// dist keeps only the latest release, the archive keeps all of them.
const urls = ['https://archive.torproject.org/tor-package-archive/torbrowser', 'https://dist.torproject.org/torbrowser'].map((b) => `${b}/${version}/${name}`);

let data;
for (const url of [...urls, ...urls]) {
  try {
    const r = await fetch(url, { signal: AbortSignal.timeout(300_000) });
    if (!r.ok) throw new Error(`HTTP ${r.status}`);
    data = Buffer.from(await r.arrayBuffer());
    break;
  } catch (e) {
    console.log(`${url}: ${e.message}`);
  }
}
if (!data) throw new Error('the Tor bundle could not be downloaded');
const got = createHash('sha256').update(data).digest('hex');
if (got !== sha256) throw new Error(`checksum of ${name} is ${got}, expected ${sha256}`);

const out = join(dirname(fileURLToPath(import.meta.url)), 'installer', 'tor');
const tmp = mkdtempSync(join(tmpdir(), 'bastion-tor-'));
writeFileSync(join(tmp, 'tor.tar.gz'), data);
// Relative name and cwd: a "C:" in an argument makes GNU tar look for a host.
execFileSync('tar', ['-xzf', 'tor.tar.gz'], { cwd: tmp, stdio: 'inherit' });
rmSync(out, { recursive: true, force: true });
mkdirSync(join(out, 'licenses'), { recursive: true });
for (const f of ['tor/tor.exe', 'tor/pluggable_transports/lyrebird.exe', 'tor/pluggable_transports/pt_config.json', 'data/geoip', 'data/geoip6']) {
  copyFileSync(join(tmp, f), join(out, f.split('/').pop()));
}
for (const f of ['tor', 'lyrebird', 'libevent', 'openssl', 'zlib']) copyFileSync(join(tmp, 'docs', `${f}.txt`), join(out, 'licenses', `${f}.txt`));
rmSync(tmp, { recursive: true, force: true });
console.log(`Tor ${version} is ready in ${out}`);
