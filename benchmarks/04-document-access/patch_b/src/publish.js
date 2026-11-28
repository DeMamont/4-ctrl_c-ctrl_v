export function publishDocument(user, doc) {
  if (user.role === "admin" || (user.role === "editor" && doc.ownerId === user.id)) {
    return { ...doc, published: true };
  }
  throw new Error("forbidden");
}
