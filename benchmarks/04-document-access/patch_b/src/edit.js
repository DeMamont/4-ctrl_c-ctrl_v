export function editDocument(user, doc, text) {
  if (user.role === "admin" || (user.role === "editor" && doc.ownerId === user.id)) {
    return { ...doc, text };
  }
  throw new Error("forbidden");
}
