# Values the module returns to the environment.

output "openbao_user_name" {
  description = "IAM user whose access key is given to OpenBao's AWS secrets engine."
  value       = aws_iam_user.openbao.name
}

output "deploy_role_arn" {
  description = "Role OpenBao assumes to issue 15-minute deploy credentials."
  value       = aws_iam_role.deploy.arn
}
