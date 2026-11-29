import { AT_SIGN, MESSAGES, MIN_PASSWORD_LENGTH } from "./messages.js";

// Flat guard clauses: each validator answers one question and returns early.
function emailError(form) {
  if (!form.email) {
    return MESSAGES.EMAIL_REQUIRED;
  }
  if (!form.email.includes(AT_SIGN)) {
    return MESSAGES.EMAIL_INVALID;
  }
  return null;
}

function passwordError(form) {
  if (!form.password) {
    return MESSAGES.PASSWORD_REQUIRED;
  }
  if (form.password.length < MIN_PASSWORD_LENGTH) {
    return MESSAGES.PASSWORD_TOO_SHORT;
  }
  return null;
}

export function validateSignup(form) {
  if (!form) {
    return [MESSAGES.FORM_REQUIRED];
  }
  const error = emailError(form) ?? passwordError(form);
  return error ? [error] : [];
}
