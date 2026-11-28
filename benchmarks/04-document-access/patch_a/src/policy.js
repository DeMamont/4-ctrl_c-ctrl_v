// The access rule is written once; every handler goes through requireModify().
export const ROLES = Object.freeze({ ADMIN: "admin", EDITOR: "editor" });
export const FORBIDDEN = "forbidden";

export function canModify(user, doc) {
  return user.role === ROLES.ADMIN || (user.role === ROLES.EDITOR && doc.ownerId === user.id);
}

export function requireModify(user, doc) {
  if (canModify(user, doc)) {
    return doc;
  }
  throw new Error(FORBIDDEN);
}
