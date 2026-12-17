import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';

const file = process.argv[2];
const original = readFileSync(file, 'utf8');
const digest = createHash('sha256').update(original).digest('hex');
if (digest !== '24f321a2fbabdac3c2ab558f3981177347b1cef7c649f24ad84cf21b7b756887') {
    throw new Error('Review the Bearer patch before changing matterbridge-webhooks');
}

const authHelper = `function wakeAuthorization(url, method) {
    if (method !== 'POST') return {};
    const target = new URL(url);
    if (target.origin !== 'https://boot.home.le-fur.com' || target.pathname !== '/wake') return {};
    if (target.username || target.password) throw new Error('Credentials are not allowed in wake URLs');

    const token = readFileSync('/run/secrets/write_token', 'utf8').trim();
    if (!token || /\\s/u.test(token)) throw new Error('The wake Bearer token is missing or malformed');
    return { Authorization: 'Bearer ' + token };
}
`;

const patched = original
    .replace("import http from 'node:http';", "import http from 'node:http';\nimport { readFileSync } from 'node:fs';")
    .replace('export async function fetch', authHelper + '\nexport async function fetch')
    .replace('    return new Promise((resolve, reject) => {', '    const authorization = wakeAuthorization(url, method);\n    return new Promise((resolve, reject) => {')
    .replace("                'Accept': 'application/json',", "                'Accept': 'application/json',\n                ...authorization,");
writeFileSync(file, patched);
