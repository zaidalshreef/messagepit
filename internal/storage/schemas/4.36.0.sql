-- Preserve user-declared incoming media types in the same order as MediaURLs.
ALTER TABLE {{ tenant "sms_mailbox" }} ADD COLUMN DeclaredMediaContentTypes TEXT NOT NULL DEFAULT '[]';
