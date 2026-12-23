export const devicePath = "/device";

export function logInForDevice(code: string): string {
  return `/login?${new URLSearchParams(code ? { next: "device", code } : { next: "device" })}`;
}

export function afterLogIn(params: URLSearchParams): string {
  if (params.get("next") !== "device") return "/";
  const code = params.get("code");
  return code ? `${devicePath}?${new URLSearchParams({ code })}` : devicePath;
}
