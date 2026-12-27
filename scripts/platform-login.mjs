// Only for pre-enrolled, disposable local browser fixtures. Never save or print OTP seeds.
import { createHmac } from 'node:crypto';
import { setTimeout as wait } from 'node:timers/promises';

export function totp(secret, time) {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
  const chars = secret.replaceAll(' ', '').replace(/=+$/, '').toUpperCase();
  if (!/^[A-Z2-7]+$/.test(chars)) throw new Error('Invalid test authenticator secret');
  const bits = Array.from(chars, (c) => alphabet.indexOf(c).toString(2).padStart(5, '0')).join('');
  const key = Buffer.from(bits.match(/.{8}/g).map((b) => parseInt(b, 2)));
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(Math.floor(time / 30000)));
  const digest = createHmac('sha1', key).update(counter).digest();
  const value = digest.readUInt32BE(digest.at(-1) & 15) & 0x7fffffff;
  return String(value % 1000000).padStart(6, '0');
}

const lastStep = new Map();

export async function submitLogin(page, secret) {
  await page.locator('#kc-login').click();
  if (!secret) return;
  await page.locator('#otp').waitFor();
  // A fresh sign-in and step-up can happen in the same 30-second window.
  const now = Date.now();
  if (lastStep.get(secret) === Math.floor(now / 30000) || now % 30000 > 27000)
    await wait(31000 - (now % 30000));
  const time = Date.now();
  lastStep.set(secret, Math.floor(time / 30000));
  await page.locator('#otp').fill(totp(secret, time));
  await page.locator('#kc-login').click();
}

export async function verifyPlatform(page, email, password, secret) {
  await page.getByRole('button', { name: 'Verify with Keycloak' }).click();
  const username = page.locator('#username');
  await page.locator('#password').waitFor();
  if (await username.isEditable()) await username.fill(email);
  await page.locator('#password').fill(password);
  const profile = page.waitForResponse(
    (r) => new URL(r.url()).pathname === '/api/v1/studio/me' && r.ok(),
    { timeout: 90000 },
  );
  await submitLogin(page, secret);
  return (await (await profile).request().allHeaders()).authorization;
}
