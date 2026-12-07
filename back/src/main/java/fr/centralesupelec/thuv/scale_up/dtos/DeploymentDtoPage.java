package fr.centralesupelec.thuv.scale_up.dtos;

import org.springframework.data.domain.Page;
import org.springframework.data.domain.PageImpl;

/**
 * A page of deployments whose element type survives erasure: Jackson sees the content as
 * DeploymentDto, so each item keeps its "type" property, which a plain PageImpl loses.
 */
public class DeploymentDtoPage extends PageImpl<DeploymentDto> {
    public DeploymentDtoPage(Page<DeploymentDto> page) {
        super(page.getContent(), page.getPageable(), page.getTotalElements());
    }
}
