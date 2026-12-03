export const MIN_PASSWORD = 12

export function passwordProblem(password: string, confirm: string): string | null {
  if (password.length < MIN_PASSWORD) return `Use at least ${MIN_PASSWORD} characters.`
  if (password.trim() !== password) return "Remove spaces at the start or end."
  if (confirm !== password) return "The passwords don't match."
  return null
}
