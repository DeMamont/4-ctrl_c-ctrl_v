// Green CI: the same suite runs against both patches and passes for both.
import { describe, test } from "node:test";
import assert from "node:assert/strict";

const DOC = { id: "d1", ownerId: "u2", text: "draft" };
const ADMIN = { id: "u1", role: "admin" };
const OWNER = { id: "u2", role: "editor" };
const OTHER_EDITOR = { id: "u3", role: "editor" };
const VIEWER = { id: "u2", role: "viewer" };

for (const variant of ["patch_a", "patch_b"]) {
  const { editDocument } = await import(`../${variant}/src/edit.js`);
  const { deleteDocument } = await import(`../${variant}/src/delete.js`);
  const { publishDocument } = await import(`../${variant}/src/publish.js`);

  describe(`04-document-access [${variant}]`, () => {
    test("admins can edit any document", () => {
      assert.equal(editDocument(ADMIN, DOC, "final").text, "final");
    });

    test("editors can modify their own documents", () => {
      assert.equal(deleteDocument(OWNER, DOC).deleted, true);
      assert.equal(publishDocument(OWNER, DOC).published, true);
    });

    test("editors cannot touch someone else's document", () => {
      assert.throws(() => editDocument(OTHER_EDITOR, DOC, "x"), /forbidden/);
    });

    test("viewers are always refused, even as owners", () => {
      assert.throws(() => deleteDocument(VIEWER, DOC), /forbidden/);
      assert.throws(() => publishDocument(VIEWER, DOC), /forbidden/);
    });
  });
}
