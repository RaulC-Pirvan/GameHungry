# Short-lived deploy credentials (task 9.7): OpenBao's AWS secrets engine logs in as the
# "openbao" IAM user and assumes the "deploy" role, which returns keys valid for 15 minutes.
# The openbao user's access key is created outside Terraform (scripts/openbao-aws-engine.sh)
# and rotated by OpenBao, so no secret ever lands in the Terraform state.

# ---------- The identity OpenBao uses ----------

resource "aws_iam_user" "openbao" {
  name = "${var.prefix}-openbao"
  path = "/system/"
}

data "aws_iam_policy_document" "openbao" {
  # Its only job: hand out deploy credentials.
  statement {
    sid       = "AssumeDeployRole"
    actions   = ["sts:AssumeRole"]
    resources = [aws_iam_role.deploy.arn]
  }

  # "bao write aws/config/rotate-root" replaces its own access key; nothing else in IAM.
  statement {
    sid       = "RotateOwnKey"
    actions   = ["iam:GetUser", "iam:CreateAccessKey", "iam:DeleteAccessKey", "iam:ListAccessKeys"]
    resources = [aws_iam_user.openbao.arn]
  }
}

resource "aws_iam_user_policy" "openbao" {
  name   = "assume-deploy-and-rotate-own-key"
  user   = aws_iam_user.openbao.name
  policy = data.aws_iam_policy_document.openbao.json
}

# ---------- The role a deploy runs as ----------

data "aws_iam_policy_document" "deploy_trust" {
  # Only the openbao user may assume it.
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "AWS"
      identifiers = [aws_iam_user.openbao.arn]
    }
  }
}

resource "aws_iam_role" "deploy" {
  name                 = "${var.prefix}-deploy"
  assume_role_policy   = data.aws_iam_policy_document.deploy_trust.json
  max_session_duration = 3600 # AWS minimum; OpenBao asks for 15 minutes
}

data "aws_iam_policy_document" "deploy" {
  # What "aws s3 sync --delete" and a rollback (task 10.6) need on the site bucket, nothing more.
  # Reading old versions lets a rollback copy them back; deleting versions is not allowed.
  statement {
    sid       = "ListSite"
    actions   = ["s3:ListBucket", "s3:ListBucketVersions"]
    resources = [var.site_bucket_arn]
  }

  statement {
    sid       = "WriteSite"
    actions   = ["s3:GetObject", "s3:GetObjectVersion", "s3:PutObject", "s3:DeleteObject"]
    resources = ["${var.site_bucket_arn}/*"]
  }

  # Refresh the CDN copy after a sync (task 10.4), on this distribution only.
  statement {
    sid       = "InvalidateCdn"
    actions   = ["cloudfront:CreateInvalidation", "cloudfront:GetInvalidation"]
    resources = [var.distribution_arn]
  }

  # Find the distribution by its comment. Listing can't be limited to one resource; it only
  # reveals distribution settings, no content.
  statement {
    sid       = "FindCdn"
    actions   = ["cloudfront:ListDistributions"]
    resources = ["*"]
  }
}

resource "aws_iam_role_policy" "deploy" {
  name   = "sync-site-and-invalidate-cdn"
  role   = aws_iam_role.deploy.id
  policy = data.aws_iam_policy_document.deploy.json
}
