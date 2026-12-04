import { cpSync, existsSync, mkdirSync, rmSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const repository = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const source = resolve(repository, 'front', 'dist');
const destination = resolve(repository, 'src', 'service', 'dist');

if (!existsSync(resolve(source, 'index.html'))) {
  throw new Error('Build front first: cd front && npm ci && npm run build');
}
if (destination !== resolve(repository, 'src/service/dist')) {
  throw new Error('Invalid embedded frontend destination');
}
rmSync(destination, { recursive: true, force: true });
mkdirSync(destination, { recursive: true });
cpSync(source, destination, { recursive: true });
console.log('Embedded React frontend in src/service/dist. Rebuild the Go binary to serve /front/.');
