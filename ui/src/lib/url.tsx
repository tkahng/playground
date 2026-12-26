export const decodeRedirectTo = (
  redirectTo: string | null,
  defaultTo: string = "/"
): URL => {
  if (!redirectTo?.length) {
    return new URL(defaultTo, window.location.origin);
  }
  // The API can encode the address once more. Decoding one that isn't encoded
  // would change values inside it, such as "%2B".
  const isEncoded = !/^(\/|https?:)/.test(redirectTo);
  return new URL(
    isEncoded ? decodeURIComponent(redirectTo) : redirectTo,
    window.location.origin,
  );
};
