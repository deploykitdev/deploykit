import { t } from "../../lang/index.ts";
import { limits } from "../../limits.gen.ts";

// Each returns an error by the field's JSON key, or none.

export type NameErrors = { name?: string };
export type EmailErrors = { email?: string };
export type PasswordErrors = { password?: string };
export type AvatarErrors = { avatar?: string };
export type TokenErrors = { name?: string };

export const avatarTypes = ["image/jpeg", "image/png", "image/webp"];

export function avatarHint() {
  return t("JPEG, PNG or WebP, up to {max} MB.", { max: limits.avatarMaxMegabytes });
}

export function passwordHint() {
  return t("At least {min, plural, one {# character} other {# characters}}.", { min: limits.passwordMin });
}

export function checkName(name: string): NameErrors {
  return name.trim() ? {} : { name: t("Enter your name.") };
}

export function checkEmail(email: string): EmailErrors {
  return email.trim() ? {} : { email: t("Enter your email address.") };
}

export function checkPassword(password: string): PasswordErrors {
  if (!password) return { password: t("Enter a new password.") };
  // In characters, as the API counts, not UTF-16 units.
  if ([...password].length < limits.passwordMin) return { password: passwordHint() };
  return {};
}

export function checkConfirm(password: string): PasswordErrors {
  return password ? {} : { password: t("Enter your current password.") };
}

export function checkAvatar(file: { type: string; size: number }): AvatarErrors {
  if (!avatarTypes.includes(file.type)) return { avatar: t("Use a JPEG, PNG or WebP picture.") };
  // The API's megabyte is 2^20 bytes.
  if (file.size > limits.avatarMaxMegabytes * 2 ** 20) return { avatar: t("Use a picture of at most {max} MB.", { max: limits.avatarMaxMegabytes }) };
  return {};
}

export function checkToken(name: string): TokenErrors {
  if (!name.trim()) return { name: t("token|Enter a name.") };
  // In characters, as the API counts, not UTF-16 units.
  if ([...name.trim()].length > limits.accessTokenNameMax) return { name: t("Use at most {max, plural, one {# character} other {# characters}}.", { max: limits.accessTokenNameMax }) };
  return {};
}
