export const devicePath = "/device";
export const logInForDevice = "/login?next=device";

export function afterLogIn(params: URLSearchParams): string {
  return params.get("next") === "device" ? devicePath : "/";
}
