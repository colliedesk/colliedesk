-- Former addresses are free again after this; the current ones stay on the workspaces.
DROP TRIGGER workspaces_keep_address ON workspaces;
DROP FUNCTION keep_workspace_address();
DROP TABLE workspace_addresses;
