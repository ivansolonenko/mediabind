// The server decides; these only give quick feedback. Keep them in step with password.go.
const MIN_PASSWORD = 8;
const MAX_PASSWORD = 128;
export const checkUsername = (username: string) => {
  const name = username.trim();
  const n = [...name].length;
  if (n < 3 || n > 64) return 'The username must be 3 to 64 characters.';
  if (/[\u0000-\u001f\u007f]/.test(name)) return 'The username must not contain control characters.';
  return '';
};
export const checkPassword = (password: string, username = '') => {
  const n = [...password].length;
  if (n < MIN_PASSWORD) return `The password must be at least ${MIN_PASSWORD} characters.`;
  if (n > MAX_PASSWORD) return `The password must be at most ${MAX_PASSWORD} characters.`;
  if (username && password.toLowerCase() === username.trim().toLowerCase()) return 'The password must differ from the username.';
  return '';
};
