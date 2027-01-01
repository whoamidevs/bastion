// Stands in for GitHub when the built app's update is tested: answers like
// "latest release" and serves the files of a folder.
//
//   node feed.mjs <folder> <version> <port>     (BASTION_UPDATE_URL=http://127.0.0.1:<port>/latest)
import { createServer } from 'node:http';
import { createHash } from 'node:crypto';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';

const [dir, version, port] = process.argv.slice(2);
const base = `http://127.0.0.1:${port}`;
const assets = readdirSync(dir).map((name) => {
  const data = readFileSync(join(dir, name));
  return { name, size: data.length, digest: 'sha256:' + createHash('sha256').update(data).digest('hex'), browser_download_url: `${base}/${encodeURIComponent(name)}` };
});
const body = '**Проверка обновления.**\n\n- **Первое изменение** и [ссылка](https://example.com).\n- Второе изменение.\n\n**Установка:** этого видно быть не должно.';
createServer((req, res) => {
  console.log(req.method, req.url);
  const name = decodeURIComponent(req.url.slice(1));
  if (name === 'latest') return res.end(JSON.stringify({ tag_name: 'v' + version, html_url: 'https://github.com/whoamidevs/bastion/releases', body, assets }));
  if (!assets.some((a) => a.name === name)) return res.writeHead(404).end();
  res.end(readFileSync(join(dir, name)));
}).listen(port, '127.0.0.1');
