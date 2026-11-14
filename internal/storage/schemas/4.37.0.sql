-- Existing templates and revisions remain standard templates without a layout.
ALTER TABLE {{ tenant "email_templates" }} ADD COLUMN Kind TEXT NOT NULL DEFAULT 'Standard' CHECK (Kind IN ('Standard', 'Layout'));
ALTER TABLE {{ tenant "email_templates" }} ADD COLUMN LayoutID TEXT NOT NULL DEFAULT '';
ALTER TABLE {{ tenant "email_template_revisions" }} ADD COLUMN Kind TEXT NOT NULL DEFAULT 'Standard' CHECK (Kind IN ('Standard', 'Layout'));
ALTER TABLE {{ tenant "email_template_revisions" }} ADD COLUMN LayoutID TEXT NOT NULL DEFAULT '';
ALTER TABLE {{ tenant "email_template_revisions" }} ADD COLUMN LayoutText TEXT NOT NULL DEFAULT '';
ALTER TABLE {{ tenant "email_template_revisions" }} ADD COLUMN LayoutHTML TEXT NOT NULL DEFAULT '';

CREATE TRIGGER {{ tenant "validate_email_layout_insert" }} BEFORE INSERT ON {{ tenant "email_templates" }}
WHEN (NEW.Kind = 'Layout' AND NEW.LayoutID <> '') OR (NEW.LayoutID <> '' AND NOT EXISTS (
 SELECT 1 FROM {{ tenant "email_templates" }} l WHERE l.ID = NEW.LayoutID AND l.EnvironmentID = NEW.EnvironmentID AND l.Kind = 'Layout'
)) BEGIN SELECT RAISE(ABORT, 'invalid email template layout'); END;

CREATE TRIGGER {{ tenant "validate_email_layout_update" }} BEFORE UPDATE OF Kind, LayoutID, EnvironmentID ON {{ tenant "email_templates" }}
WHEN NEW.Kind <> OLD.Kind OR NEW.EnvironmentID <> OLD.EnvironmentID OR (NEW.Kind = 'Layout' AND NEW.LayoutID <> '') OR (NEW.LayoutID <> '' AND NOT EXISTS (
 SELECT 1 FROM {{ tenant "email_templates" }} l WHERE l.ID = NEW.LayoutID AND l.EnvironmentID = NEW.EnvironmentID AND l.Kind = 'Layout'
)) BEGIN SELECT RAISE(ABORT, 'invalid email template layout'); END;

-- Deleting an environment still removes all its templates through the existing
-- trigger; deleting a live layout directly must not orphan its dependants.
CREATE TRIGGER {{ tenant "protect_used_email_layout" }} BEFORE DELETE ON {{ tenant "email_templates" }}
WHEN OLD.Kind = 'Layout' AND EXISTS (SELECT 1 FROM {{ tenant "project_environments" }} e WHERE e.ID = OLD.EnvironmentID)
 AND EXISTS (SELECT 1 FROM {{ tenant "email_templates" }} t WHERE t.EnvironmentID = OLD.EnvironmentID AND t.LayoutID = OLD.ID)
BEGIN SELECT RAISE(ABORT, 'email layout in use'); END;
