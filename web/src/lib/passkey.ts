import { api } from './api';

export async function passkey(password?: string) {
  const register = password !== undefined;
  const path = register ? '/api/me/passkeys' : '/api/passkeys/login';
  if (!window.PublicKeyCredential || !PublicKeyCredential.parseCreationOptionsFromJSON) throw Error('Passkeys require HTTPS and a supported browser.');
  const { publicKey } = await api('POST', path + '/begin', { password });
  const result = register
    ? await navigator.credentials.create({publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(publicKey)})
    : await navigator.credentials.get({publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(publicKey)});
  if (!(result instanceof PublicKeyCredential)) throw Error('Passkey cancelled');
  await api('POST', path + '/finish', result.toJSON());
}
