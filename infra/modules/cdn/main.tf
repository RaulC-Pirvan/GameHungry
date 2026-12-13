# CloudFront in front of the site bucket (task 10.4: enough to test invalidations on Floci).
# Phase 14 completes it for production: origin access control, the domain and its certificate.

resource "aws_cloudfront_distribution" "site" {
  enabled             = true
  comment             = var.name # the deploy finds the distribution by this comment
  default_root_object = "index.html"
  price_class         = "PriceClass_100" # Europe and North America edge locations only: cheapest

  origin {
    origin_id   = "site-bucket"
    domain_name = var.bucket_regional_domain_name
  }

  default_cache_behavior {
    target_origin_id       = "site-bucket"
    viewer_protocol_policy = "redirect-to-https"
    allowed_methods        = ["GET", "HEAD"]
    cached_methods         = ["GET", "HEAD"]
    compress               = true

    # AWS managed policy "UseOriginCacheControlHeaders-QueryStrings": keeps each object as long as
    # its Cache-Control says (pages 5 min, assets 1 year) and keys the cache on the query string,
    # so /static/style.css?v=<new hash> is a new object. "CachingOptimized" ignores query strings.
    cache_policy_id = "4cc15a8a-d715-48a4-82b8-cc0b614638fe"
  }

  restrictions {
    geo_restriction {
      restriction_type = "none"
    }
  }

  viewer_certificate {
    cloudfront_default_certificate = true # *.cloudfront.net until the domain arrives (phase 14)
  }
}
