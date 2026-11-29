export function deleteDocument(user, doc) {
  if (user.role === "admin" || (user.role === "editor" && doc.ownerId === user.id)) {
    return { ...doc, deleted: true };
  }
  throw new Error("forbidden");
}
