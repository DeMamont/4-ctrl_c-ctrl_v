export function validateSignup(form) {
  const errors = [];
  if (form) {
    if (form.email) {
      if (form.email.includes("@")) {
        if (form.password) {
          if (form.password.length < 12) {
            errors.push("password too short");
          }
        } else {
          errors.push("password required");
        }
      } else {
        errors.push("email invalid");
      }
    } else {
      errors.push("email required");
    }
  } else {
    errors.push("form required");
  }
  return errors;
}
