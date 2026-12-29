import { components } from "@/schema";
import { ErrorModel } from "@/schema.types";

export class ApiError extends Error {
  constructor(detail: string);
  constructor(
    detail?: string,
    title?: string,
    status?: number,
    errors?: components["schemas"]["ErrorDetail"][] | null,
    type?: string
  );
  constructor(
    readonly detail?: string,
    readonly title?: string,
    readonly status?: number,
    readonly errors?: components["schemas"]["ErrorDetail"][] | null,
    readonly type: string = "ApiError"
  ) {
    super(detail);
  }

  static isApiError(error: unknown): error is ApiError {
    if (error instanceof ApiError) {
      return true;
    }
    return false;
  }

  static fromErrorModel(error: ErrorModel): ApiError {
    return new ApiError(
      error.detail,
      error.title,
      error.status,
      error.errors,
      error.type
    );
  }
}
export const GetError = <T extends Error>(error: T): ApiError => {
  if (error instanceof ApiError) {
    return error;
  }
  if (isErrorModel(error)) {
    return ApiError.fromErrorModel(error);
  }
  return new ApiError(error.message);
};

/**
 * Whether this is the body of a failed request. Don't look for `$schema`: only errors made by
 * huma have it, not those from middleware or services.
 */
export const isErrorModel = (error: unknown): error is ErrorModel => {
  return (
    typeof error === "object" &&
    error !== null &&
    !(error instanceof Error) &&
    "status" in error &&
    typeof error.status === "number"
  );
};
