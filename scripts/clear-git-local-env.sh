# Source before running tests that may create Git repositories.
git_local_env_vars=$(git rev-parse --local-env-vars) || return 1
for git_local_env_var in $git_local_env_vars; do
    unset "$git_local_env_var" || return 1
done
unset git_local_env_vars git_local_env_var
