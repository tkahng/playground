import { z } from "zod";

// Forms show these messages to users. They apply when a schema sets no message
// of its own.
z.config({
  customError: (issue) => {
    switch (issue.code) {
      case "invalid_type":
        if (issue.input === undefined) return "Required";
        if (issue.expected === "int") return "Must be a whole number";
        if (issue.expected === "number") return "Must be a number";
        return undefined;
      case "invalid_value":
        return issue.input === undefined ? "Required" : undefined;
      case "too_small":
        if (issue.origin === "string")
          return `String must contain at least ${issue.minimum} character(s)`;
        if (issue.origin === "array")
          return `Array must contain at least ${issue.minimum} element(s)`;
        if (issue.origin === "number" || issue.origin === "int")
          return `Number must be greater than ${issue.inclusive ? "or equal to " : ""}${issue.minimum}`;
        return undefined;
      case "too_big":
        if (issue.origin === "string")
          return `String must contain at most ${issue.maximum} character(s)`;
        if (issue.origin === "array")
          return `Array must contain at most ${issue.maximum} element(s)`;
        if (issue.origin === "number" || issue.origin === "int")
          return `Number must be less than ${issue.inclusive ? "or equal to " : ""}${issue.maximum}`;
        return undefined;
      default:
        return undefined;
    }
  },
});
