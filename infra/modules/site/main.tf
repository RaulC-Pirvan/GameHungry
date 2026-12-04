# Resources of the site module: two private S3 buckets.
#   site  – the generated HTML (dist/), replaced on every publish; versioned for rollback
#   media – original images, never touched by a publish

# ---------- Site bucket ----------

resource "aws_s3_bucket" "site" {
  bucket        = "${var.prefix}-site"
  force_destroy = var.force_destroy
}

# Keep previous versions of every file, so a bad publish can be rolled back.
resource "aws_s3_bucket_versioning" "site" {
  bucket = aws_s3_bucket.site.id

  versioning_configuration {
    status = "Enabled"
  }
}

# Never public: only CloudFront will read it (phase 14).
resource "aws_s3_bucket_public_access_block" "site" {
  bucket = aws_s3_bucket.site.id

  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

# ---------- Media bucket ----------

resource "aws_s3_bucket" "media" {
  bucket        = "${var.prefix}-media"
  force_destroy = var.force_destroy
}

resource "aws_s3_bucket_public_access_block" "media" {
  bucket = aws_s3_bucket.media.id

  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}